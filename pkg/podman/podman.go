package podman

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/logger"
)

// goos is a package-level seam so tests can exercise per-OS behavior on any host.
var goos = runtime.GOOS

var (
	cacheMu       sync.RWMutex
	cachedRunning bool
	lastCheckTime time.Time
)

// Returns a cached status if queried within 10s to avoid high CPU usage
// from spawning 'podman info' sub-processes on every telemetry tick.
func IsRunning() bool {
	cacheMu.RLock()
	if time.Since(lastCheckTime) < 10*time.Second {
		running := cachedRunning
		cacheMu.RUnlock()
		return running
	}
	cacheMu.RUnlock()

	cacheMu.Lock()
	defer cacheMu.Unlock()

	// Double-check after acquiring write lock
	if time.Since(lastCheckTime) < 10*time.Second {
		return cachedRunning
	}

	path, err := exec.LookPath("podman")
	if err != nil {
		cachedRunning = false
		lastCheckTime = time.Now()
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	out, err := exec.CommandContext(ctx, path, "info", "--format", "{{.Host.Security.Rootless}}").CombinedOutput()
	ok := err == nil
	if !ok {
		logger.Error("podman readiness check failed", "elapsed", time.Since(start), "error", err, "output", strings.TrimSpace(string(out)))
	}
	cachedRunning, lastCheckTime = ok, time.Now()
	if !ok {
		lastCheckTime = time.Time{}
	}
	return ok
}

// installCommand returns the shell command that installs podman on the given OS.
func installCommand(os string) (string, []string) {
	if os == "darwin" {
		return "sh", []string{"-c", "brew install podman"}
	}
	return "sh", []string{"-c", "sudo apt-get update && sudo apt-get install -y podman"}
}

// startupCommands returns the commands that bring the podman engine up on the
// given OS: the rootless user socket via systemd on Linux, the VM via
// 'podman machine' on macOS.
func startupCommands(os, podmanPath string) [][]string {
	if os == "darwin" {
		return [][]string{
			{podmanPath, "machine", "init"}, // errors harmlessly if a machine already exists
			{podmanPath, "machine", "start"},
		}
	}
	return [][]string{
		{"systemctl", "--user", "start", "podman.socket"},
		{podmanPath, "machine", "start"},
	}
}

// Checks if the 'podman' binary exists in PATH.
func EnsureInstalled() (string, error) {
	path, err := exec.LookPath("podman")
	if err == nil {
		return path, nil
	}

	logger.Info("Podman binary not found, initiating installation...")

	name, args := installCommand(goos)
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Error("Failed to install Podman package", "error", err)
		return "", fmt.Errorf("failed to install Podman: %w", err)
	}

	path, err = exec.LookPath("podman")
	if err != nil {
		logger.Error("Podman installed but binary not found in PATH", "error", err)
		return "", fmt.Errorf("podman installed but not found in PATH: %w", err)
	}

	logger.Info("Podman installed successfully", "path", path)
	return path, nil
}

// Verifies that the Podman service/engine is responding. The runscPath
// variadic is accepted for backwards compatibility but unused: gVisor wiring
// lives in pkg/tools and is Linux-only.
func EnsureRunning(podmanPath string, runscPath ...string) error {
	if IsRunning() {
		logger.Info("Podman engine is responsive")
		return nil
	}

	logger.Info("Podman service is not active, attempting service startup...")

	for _, c := range startupCommands(goos, podmanPath) {
		_ = exec.Command(c[0], c[1:]...).Run()
	}

	// Invalidate cache to force an immediate re-check
	cacheMu.Lock()
	lastCheckTime = time.Time{}
	cacheMu.Unlock()

	if !IsRunning() {
		logger.Error("Podman engine failed to respond after startup attempts")
		return fmt.Errorf("podman engine is not responding")
	}

	logger.Info("Podman service initialized and ready")
	return nil
}
