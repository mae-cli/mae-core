package ollama

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/mae-cli/mae-core/pkg/logger"
)

// A child 'ollama serve' process owned by this program.
type Server struct {
	Cmd  *exec.Cmd
	done chan struct{} // closed when the process has exited (Wait returned)
}

func NewServer(cmd *exec.Cmd, done chan struct{}) *Server {
	return &Server{Cmd: cmd, done: done}
}

// Launches 'ollama serve' in its own process group with the given config.
// The process group lets Shutdown signal Ollama and its runner subprocesses together.
func StartServer(ollamaPath string, cfg Config) (*Server, error) {
	cmd := exec.Command(ollamaPath, "serve")
	cmd.Env = append(os.Environ(), cfg.env()...) // later entries win over inherited ones
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Linux/macOS

	if err := cmd.Start(); err != nil {
		logger.Error("Failed to start Ollama server", "error", err)
		return nil, fmt.Errorf("failed to start ollama server: %w", err)
	}

	done := make(chan struct{})
	s := NewServer(cmd, done)

	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	logger.Info("Ollama server started", "pid", cmd.Process.Pid, "config", fmt.Sprintf("%+v", cfg))
	InvalidateCache()

	return s, nil
}

// Sends SIGTERM to the whole process group, then SIGKILL after 5 seconds.
// Safe to call more than once and on a nil Server.
func (s *Server) Shutdown() {
	if s == nil || s.Cmd == nil || s.Cmd.Process == nil {
		return
	}
	select {
	case <-s.done:
		return
	default:
	}

	logger.Info("Shutting down child Ollama process...")
	pgid := -s.Cmd.Process.Pid // negative pid = the whole process group

	if err := syscall.Kill(pgid, syscall.SIGTERM); err != nil {
		logger.Warn("SIGTERM to Ollama group failed, killing", "error", err)
		_ = syscall.Kill(pgid, syscall.SIGKILL)
	}

	select {
	case <-s.done:
		logger.Info("Ollama server stopped gracefully")
	case <-time.After(5 * time.Second):
		logger.Warn("Ollama did not stop within timeout, forcing kill")
		_ = syscall.Kill(pgid, syscall.SIGKILL)
		<-s.done
	}

	InvalidateCache()
}
