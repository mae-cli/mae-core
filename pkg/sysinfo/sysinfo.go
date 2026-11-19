package sysinfo

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// ─── CPU ──────────────────────────────────────────────────────────────────────
// Reads /proc/stat directly instead of gopsutil, which silently returns 0
// on Android/Termux kernels.
//
// No sleep — designed to be called once per heartbeat tick. The tick interval
// becomes the sample window naturally. Returns 0 on the first call.
// If the kernel hasn't updated counters between calls (common on idle Android),
// returns 0 without advancing the baseline so the next call gets a longer window.

var (
	prevCPU      cpuStat
	prevCPUMu    sync.Mutex
	prevCPUReady bool
)

type cpuStat struct {
	total uint64
	idle  uint64
}

// ─── RAM ──────────────────────────────────────────────────────────────────────
// Reads /proc/meminfo directly. gopsutil's mem.VirtualMemory() misreads
// Android's layout (large Cached values skew the used calculation).

type MemStat struct {
	TotalMB uint64
	UsedMB  uint64
}

func readCPUStat() (cpuStat, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuStat{}, fmt.Errorf("open /proc/stat: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return cpuStat{}, fmt.Errorf("unexpected /proc/stat format")
		}
		var vals [10]uint64
		for i := 1; i < len(fields) && i <= 10; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return cpuStat{}, fmt.Errorf("parse /proc/stat field %d: %w", i, err)
			}
			vals[i-1] = v
		}
		idle := vals[3] + vals[4]
		var total uint64
		for _, v := range vals {
			total += v
		}
		return cpuStat{total: total, idle: idle}, nil
	}
	if err := scanner.Err(); err != nil {
		return cpuStat{}, fmt.Errorf("scan /proc/stat: %w", err)
	}
	return cpuStat{}, fmt.Errorf("/proc/stat: no cpu line found")
}

// Returns CPU usage % via persistent /proc/stat diff.
// No sleep. Call once per tick.
func CpuPercentDirect() (float32, error) {
	current, err := readCPUStat()
	if err != nil {
		return 0, err
	}

	prevCPUMu.Lock()
	defer prevCPUMu.Unlock()

	if !prevCPUReady {
		prevCPU = current
		prevCPUReady = true
		return 0, nil
	}

	totalDiff := float64(current.total - prevCPU.total)
	idleDiff := float64(current.idle - prevCPU.idle)

	if totalDiff == 0 {
		return 0, nil // don't advance — accumulate longer window
	}

	prevCPU = current
	return float32((totalDiff - idleDiff) / totalDiff * 100), nil
}

func ReadMemStat() (MemStat, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return MemStat{}, fmt.Errorf("open /proc/meminfo: %w", err)
	}
	defer f.Close()

	fields := map[string]uint64{}
	want := map[string]bool{
		"MemTotal": true, "MemFree": true,
		"MemAvailable": true, "Buffers": true, "Cached": true,
	}

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		if !want[key] {
			continue
		}
		val, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			continue
		}
		fields[key] = val // kB
	}
	if err := scanner.Err(); err != nil {
		return MemStat{}, fmt.Errorf("scan /proc/meminfo: %w", err)
	}

	total, ok := fields["MemTotal"]
	if !ok || total == 0 {
		return MemStat{}, fmt.Errorf("/proc/meminfo: MemTotal missing")
	}

	var available uint64
	if avail, ok := fields["MemAvailable"]; ok {
		available = avail
	} else {
		available = fields["MemFree"] + fields["Buffers"] + fields["Cached"]
	}

	return MemStat{
		TotalMB: total / 1024,
		UsedMB:  (total - available) / 1024,
	}, nil
}
