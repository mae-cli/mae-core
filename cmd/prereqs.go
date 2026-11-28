package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/podman"
	"github.com/spf13/cobra"
)

// Seams for tests, same pattern as pkg/podman's goos var.
var (
	lookPath        = exec.LookPath
	ollamaRunning   = ollama.IsOllamaRunning
	ollamaEnsure    = ollama.EnsureInstalled
	ollamaWait      = ollama.WaitUntilReady
	podmanRunning   = podman.IsRunning
	podmanEnsure    = podman.EnsureInstalled
	podmanEnsureRun = podman.EnsureRunning
)

const prereqWait = 30 * time.Second

var errOllamaManual = errors.New("ollama is required for `mae run` but is not installed/running — " +
	"install: curl -fsSL https://ollama.com/install.sh | sh ; start: sudo systemctl enable --now ollama ; " +
	"pull a model: ollama pull llama3.2")

const podmanManual = "podman is needed for sandboxed tools (run_code/run_file/shell_exec) — " +
	"install: https://docs.podman.io/en/latest/installation.html ; " +
	"Linux rootless: sudo apt-get install -y podman && systemctl --user enable --now podman.socket"

// ensurePrereqs checks ollama and podman before a run starts. Interactive
// runs are offered to install/start them (explicit y/N per step); headless
// runs never install anything — ollama missing is a hard error, podman only
// a warning (chat-only tasks work without it).
func ensurePrereqs(ctx context.Context, cmd *cobra.Command, interactive bool) error {
	if err := ensureOllama(ctx, cmd, interactive); err != nil {
		return err
	}
	return ensurePodman(cmd, interactive)
}

func ensureOllama(ctx context.Context, cmd *cobra.Command, interactive bool) error {
	if _, err := lookPath("ollama"); err == nil && ollamaRunning() {
		return nil
	}
	if !interactive {
		return errOllamaManual
	}
	if _, err := lookPath("ollama"); err != nil {
		if !confirm(cmd, "ollama is required but not installed — install now via https://ollama.com/install.sh? [y/N] ") {
			return errOllamaManual
		}
		logger.PrintStderrInfo("installing ollama...")
		if _, err := ollamaEnsure(); err != nil {
			return fmt.Errorf("install ollama: %w", err)
		}
	}
	if err := ollamaWait(ctx, prereqWait); err == nil {
		return nil
	}
	if !confirm(cmd, "ollama is still not responding on :11434 — start the service now (systemctl enable --now ollama)? [y/N] ") {
		return errOllamaManual
	}
	startOllamaService()
	if err := ollamaWait(ctx, prereqWait); err != nil {
		return fmt.Errorf("%w (ollama did not come up: %v)", errOllamaManual, err)
	}
	return nil
}

func startOllamaService() {
	if os.Geteuid() == 0 {
		_ = exec.Command("systemctl", "enable", "--now", "ollama").Run()
		return
	}
	_ = exec.Command("sudo", "systemctl", "enable", "--now", "ollama").Run()
}

func ensurePodman(cmd *cobra.Command, interactive bool) error {
	path, err := lookPath("podman")
	if err == nil && podmanRunning() {
		return nil
	}
	if !interactive {
		logger.PrintStderrWarn("podman not available — %s", podmanManual)
		return nil
	}
	if err != nil {
		if !confirm(cmd, "podman not found — install now (apt-get on Linux / brew on macOS)? [y/N] ") {
			logger.PrintStderrWarn("continuing without podman — %s", podmanManual)
			return nil
		}
		logger.PrintStderrInfo("installing podman...")
		p, err := podmanEnsure()
		if err != nil {
			return fmt.Errorf("install podman: %w", err)
		}
		path = p
	}
	if !podmanRunning() {
		if !confirm(cmd, "podman engine is not running — start it now (podman.socket / podman machine)? [y/N] ") {
			logger.PrintStderrWarn("continuing without podman — %s", podmanManual)
			return nil
		}
		if err := podmanEnsureRun(path); err != nil {
			logger.PrintStderrWarn("could not start podman: %v — %s", err, podmanManual)
		}
	}
	return nil
}
