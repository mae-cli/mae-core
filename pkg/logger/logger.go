package logger

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/charmbracelet/lipgloss"
	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/muesli/termenv"
)

var (
	consoleOut io.Writer = os.Stdout
	consoleErr io.Writer = os.Stderr
)

// Returns the currently configured console output writer.
func ConsoleOut() io.Writer {
	return consoleOut
}

// Returns the currently configured console error writer.
func ConsoleErr() io.Writer {
	return consoleErr
}

// -----------------------------------------------------------------------------
// Stream Configuration & Options
// -----------------------------------------------------------------------------

// Disables ANSI color output globally (call from Cobra PersistentPreRunE).
func SetNoColor(disable bool) {
	if disable {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
}

// Redirects standard output (e.g., cmd.OutOrStdout()).
func SetConsoleOutput(w io.Writer) {
	if w != nil {
		consoleOut = w
	}
}

// Redirects error/diagnostic output (e.g., cmd.ErrOrStderr()).
func SetConsoleError(w io.Writer) {
	if w != nil {
		consoleErr = w
	}
}

// -----------------------------------------------------------------------------
// Logger Lifecycle
// -----------------------------------------------------------------------------

// Opens (or creates) mae.log and configures slog + stdlib log.
func InitLogger() (func(), error) {
	maeDir, err := config.GetMaeDir()
	if err != nil {
		return nil, fmt.Errorf("cannot initialize logger, root dir missing: %w", err)
	}

	logDir := filepath.Join(maeDir, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}

	logPath := filepath.Join(logDir, "mae.log")
	f, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}

	// Configure slog text handler for file output
	handler := slog.NewTextHandler(f, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	slog.SetDefault(slog.New(handler))

	// Redirect stdlib log output to the file as well
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cleanup := func() {
		_ = f.Close()
		log.SetOutput(os.Stderr)
	}

	return cleanup, nil
}

// Silences file logging by routing both slog and stdlib log to io.Discard.
func Discard() {
	handler := slog.NewTextHandler(io.Discard, nil)
	slog.SetDefault(slog.New(handler))
	log.SetOutput(io.Discard)
}

// -----------------------------------------------------------------------------
// Background File-Only Structured Logging
// -----------------------------------------------------------------------------

func Info(msg string, args ...any)  { slog.Info(msg, args...) }
func Warn(msg string, args ...any)  { slog.Warn(msg, args...) }
func Error(msg string, args ...any) { slog.Error(msg, args...) }
func Debug(msg string, args ...any) { slog.Debug(msg, args...) }
