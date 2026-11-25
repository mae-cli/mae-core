package ollama

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/logger"
)

// -----------------------------------------------------------------------------
// Constants & Configuration
// -----------------------------------------------------------------------------

const (
	defaultNumCtx  = 8192 * 2
	OllamaEndpoint = "http://localhost:11434"
)

// DefaultNumCtx is the context window used when no override is configured.
func DefaultNumCtx() uint64 { return defaultNumCtx }

// Holds the Ollama server settings that control VRAM / KV cache usage.
type Config struct {
	NumParallel     int    // KV cache is allocated per slot, so keep at 1 unless needed
	MaxLoadedModels int    // each resident model holds its own weights + KV cache
	FlashAttention  bool   // required for KV cache quantization
	KVCacheType     string // "f16" (default), "q8_0" (~half), "q4_0" (~quarter)
	ContextLength   int    // default num_ctx when a request doesn't set one
}

func DefaultConfig() Config {
	return Config{
		NumParallel:     3,
		MaxLoadedModels: 3,
		FlashAttention:  true,
		KVCacheType:     "q8_0",
		ContextLength:   defaultNumCtx,
	}
}

func (c Config) env() []string {
	env := []string{
		"OLLAMA_NUM_PARALLEL=" + strconv.Itoa(c.NumParallel),
		"OLLAMA_MAX_LOADED_MODELS=" + strconv.Itoa(c.MaxLoadedModels),
	}
	if c.FlashAttention {
		env = append(env, "OLLAMA_FLASH_ATTENTION=1")
	}
	if c.KVCacheType != "" {
		env = append(env, "OLLAMA_KV_CACHE_TYPE="+c.KVCacheType)
	}
	if c.ContextLength > 0 {
		env = append(env, "OLLAMA_CONTEXT_LENGTH="+strconv.Itoa(c.ContextLength))
	}
	return env
}

// -----------------------------------------------------------------------------
// Lifecycle & Status Checks (Public API)
// -----------------------------------------------------------------------------

// Checks if Ollama responds on port 11434.
// Results are cached for 10 seconds to keep telemetry polling cheap.
func IsOllamaRunning() bool {
	cacheMu.RLock()
	if time.Since(lastCheckTime) < 10*time.Second {
		running := cachedRunning
		cacheMu.RUnlock()
		return running
	}
	cacheMu.RUnlock()

	cacheMu.Lock()
	defer cacheMu.Unlock()

	if time.Since(lastCheckTime) < 10*time.Second {
		return cachedRunning
	}

	cachedRunning = checkNow()
	lastCheckTime = time.Now()
	return cachedRunning
}

// Polls Ollama (uncached) until it responds, the timeout
// elapses, or ctx is cancelled. It refreshes the cache once ready.
func WaitUntilReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()

	for {
		if checkNow() {
			InvalidateCache()
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("ollama did not respond within %v", timeout)
		case <-tick.C:
		}
	}
}

// Forces a re-check on the next call to IsOllamaRunning.
func InvalidateCache() {
	cacheMu.Lock()
	lastCheckTime = time.Time{}
	cacheMu.Unlock()
}

// Checks if the 'ollama' binary exists in PATH and installs it if missing.
func EnsureInstalled() (string, error) {
	path, err := exec.LookPath("ollama")
	if err == nil {
		return path, nil
	}

	logger.Info("Ollama binary not found. Starting installation...")

	cmd := exec.Command("sh", "-c", "curl -fsSL https://ollama.com/install.sh | sh")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Error("Ollama installation failed", "error", err)
		return "", fmt.Errorf("ollama installation failed: %w", err)
	}

	logger.Info("Ollama installation completed successfully")

	path, err = exec.LookPath("ollama")
	if err != nil {
		logger.Error("Ollama installed but binary not found in PATH", "error", err)
		return "", fmt.Errorf("ollama installed but binary not found in PATH: %w", err)
	}
	return path, nil
}

// -----------------------------------------------------------------------------
// Internal Implementation Details & State
// -----------------------------------------------------------------------------

var (
	cacheMu       sync.RWMutex
	lastCheckTime time.Time
	cachedRunning bool
)

// Performs an uncached health check.
func checkNow() bool {
	client := http.Client{Timeout: 1 * time.Second}
	resp, err := client.Get(OllamaEndpoint)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
