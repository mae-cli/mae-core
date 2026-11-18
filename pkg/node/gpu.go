package node

import (
	"context"
	"encoding/xml"
	"log"
	"os/exec"
	"strconv"
	"strings"
)

// ── nvidia-smi XML types ──────────────────────────────────────────────────────
type GpuInfo struct {
	Name        string
	VramTotalMb uint64
	VramUsedMb  uint64
	VramFreeMb  uint64

	// nil = this probe couldn't read it (distinct from a real 0)
	UtilPercent *float32
	TempC       *float32
	PowerW      *float32
	PowerLimitW *float32
}

// GpuProbe detects GPUs for one vendor/platform.
type GpuProbe interface {
	Name() string
	// Returns (nil, nil) if this probe doesn't apply to this machine.
	// Returns an error only for real failures (tool present but broke).
	Collect(ctx context.Context) ([]GpuInfo, error)
}

type nvidiaSMILog struct {
	GPUs []nvidiaGPU `xml:"gpu"`
}

type nvidiaGPU struct {
	ProductName   string      `xml:"product_name"`
	FBMemory      nvidiaMem   `xml:"fb_memory_usage"`
	Utilization   nvidiaUtil  `xml:"utilization"`
	Temperature   nvidiaTemp  `xml:"temperature"`
	PowerReadings nvidiaPower `xml:"gpu_power_readings"`
}

type nvidiaMem struct {
	Total string `xml:"total"` // "16376 MiB"
	Used  string `xml:"used"`
	Free  string `xml:"free"`
}

type nvidiaUtil struct {
	GpuUtil string `xml:"gpu_util"` // "0 %"
}

type nvidiaTemp struct {
	GpuTemp string `xml:"gpu_temp"` // "36 C"
}

type nvidiaPower struct {
	InstantPowerDraw  string `xml:"instant_power_draw"`  // "11.17 W"
	CurrentPowerLimit string `xml:"current_power_limit"` // "320.00 W"
}

type nvidiaProbe struct{}

func (nvidiaProbe) Name() string { return "nvidia" }

func (nvidiaProbe) Collect(ctx context.Context) ([]GpuInfo, error) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return nil, nil // not applicable, not an error
	}
	out, err := exec.CommandContext(ctx, "nvidia-smi", "-x", "-q").Output()
	if err != nil {
		return nil, err
	}
	return parseNvidiaSMI(out) // now returns []GpuInfo
}

func parseNvidiaSMI(data []byte) ([]GpuInfo, error) {
	var log nvidiaSMILog
	if err := xml.Unmarshal(data, &log); err != nil {
		return nil, err
	}

	out := make([]GpuInfo, 0, len(log.GPUs))
	for _, g := range log.GPUs {
		utilPct := parsePercent(g.Utilization.GpuUtil)
		tempC := parseCelsius(g.Temperature.GpuTemp)
		powerW := parseWatts(g.PowerReadings.InstantPowerDraw)
		powerLimitW := parseWatts(g.PowerReadings.CurrentPowerLimit)

		out = append(out, GpuInfo{
			Name:        g.ProductName,
			VramTotalMb: parseMiB(g.FBMemory.Total),
			VramUsedMb:  parseMiB(g.FBMemory.Used),
			VramFreeMb:  parseMiB(g.FBMemory.Free),
			UtilPercent: &utilPct,
			TempC:       &tempC,
			PowerW:      &powerW,
			PowerLimitW: &powerLimitW,
		})
	}
	return out, nil
}

// ── Parsers ───────────────────────────────────────────────────────────────────

func parseMiB(s string) uint64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "MiB")
	v, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return v
}

func parsePercent(s string) float32 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 32)
	return float32(v)
}

func parseCelsius(s string) float32 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "C")
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 32)
	return float32(v)
}

func parseWatts(s string) float32 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "W")
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 32)
	return float32(v)
}

// TODO: add other probes
var gpuProbes = []GpuProbe{nvidiaProbe{} /*, amdProbe{}, appleProbe{} later */}

// CollectGpuInfo queries nvidia-smi for full GPU stats and returns one
// GpuInfo per attached GPU. Returns nil slice (no error) if nvidia-smi
// is not available — caller should treat as "no GPU on this node".
func CollectGpuInfo(ctx context.Context) []GpuInfo {
	for _, p := range gpuProbes {
		gpus, err := p.Collect(ctx)
		if err != nil {
			log.Printf("gpu: %s probe failed: %v", p.Name(), err)
			continue
		}
		if len(gpus) > 0 {
			return gpus
		}
	}
	return nil // CPU-only
}

// CollectVramTotal sums total VRAM across all GPUs. Kept for compat.
func CollectVramTotal(ctx context.Context) uint64 {
	var total uint64
	for _, g := range CollectGpuInfo(ctx) {
		total += g.VramTotalMb
	}
	return total
}
