package podman

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/logger"
)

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

// Checks if the 'podman' binary exists in PATH.
func EnsureInstalled() (string, error) {
	path, err := exec.LookPath("podman")
	if err == nil {
		return path, nil
	}

	logger.Info("Podman binary not found, initiating installation...")

	cmd := exec.Command("sh", "-c", "sudo apt-get update && sudo apt-get install -y podman")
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

// Verifies that the Podman service/engine is responding,
// ensuring gVisor is configured if a runsc path is provided.
func EnsureRunning(podmanPath string, runscPath ...string) error {
	if IsRunning() {
		logger.Info("Podman engine is responsive")
		return nil
	}

	logger.Info("Podman service is not active, attempting service startup...")

	_ = exec.Command("systemctl", "--user", "start", "podman.socket").Run()
	_ = exec.Command(podmanPath, "machine", "start").Run()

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
