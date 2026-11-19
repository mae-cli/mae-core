package logger

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/muesli/termenv"
)

// -----------------------------------------------------------------------------
// Package Variables & Styles
// -----------------------------------------------------------------------------

var (
	// Default console outputs
	consoleOut io.Writer = os.Stdout
	consoleErr io.Writer = os.Stderr

	// Table text styles
	headerText = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#94A3B8"})
	nameText   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"})

	// Badges
	infoBadge = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}).
			Width(8)

	okBadge = lipgloss.NewStyle().
		Foreground(lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"}).
		Bold(true).
		Width(8)

	warnBadge = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}).
			Bold(true).
			Width(8)

	errBadge = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}).
			Bold(true).
			Width(8)

	actionBadge = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#9333EA", Dark: "#C084FC"}).
			Bold(true).
			Width(8)

	// Text Styles
	dimText    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#94A3B8"})
	okText     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"})
	okTextBold = okText.Bold(true)
	warnText   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FDE68A"})
	errText    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#FCA5A5"})
)

// Add this to your logger package
func Dim(format string, a ...any) string {
	msg := fmt.Sprintf(format, a...)
	return dimText.Render(msg)
}

// Returns the currently configured console output writer.
func ConsoleOut() io.Writer {
	return consoleOut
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

// Allows redirecting standard output (e.g., cmd.OutOrStdout()).
func SetConsoleOutput(w io.Writer) {
	if w != nil {
		consoleOut = w
	}
}

// Allows redirecting error/diagnostic output (e.g., cmd.ErrOrStderr()).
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
		return nil, fmt.Errorf("cannot initialise logger, root dir missing: %w", err)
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

// -----------------------------------------------------------------------------
// User-Facing Colored CLI Output (Stdout / ConsoleOut)
// -----------------------------------------------------------------------------

func PrintInfo(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg)
	fmt.Fprintf(consoleOut, "  %s %s\n", infoBadge.Render("[INFO]"), dimText.Render(msg))
}

func PrintOK(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg, "status", "ok")
	fmt.Fprintf(consoleOut, "  %s %s\n", okBadge.Render("[OK]"), okText.Render(msg))
}

func PrintOKBold(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg, "status", "ok")
	fmt.Fprintf(consoleOut, "  %s %s\n", okBadge.Render("[OK]"), okTextBold.Render(msg))
}

func PrintWarn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Warn(msg)
	fmt.Fprintf(consoleOut, "  %s %s\n", warnBadge.Render("[WARN]"), warnText.Render(msg))
}

func PrintAction(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg, "type", "approval_prompt")
	fmt.Fprintf(consoleOut, "  %s %s\n", actionBadge.Render("[ACTION]"), dimText.Render(msg))
}

// -----------------------------------------------------------------------------
// User-Facing Colored CLI Output (Stderr / ConsoleErr)
// -----------------------------------------------------------------------------

func PrintError(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Error(msg)
	fmt.Fprintf(consoleErr, "  %s %s\n", errBadge.Render("[ERR]"), errText.Render(msg))
}

func PrintStderrInfo(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg)
	fmt.Fprintf(consoleErr, "  %s %s\n", infoBadge.Render("[INFO]"), dimText.Render(msg))
}

func PrintStderrOK(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Info(msg, "status", "ok")
	fmt.Fprintf(consoleErr, "  %s %s\n", okBadge.Render("[OK]"), okText.Render(msg))
}

func PrintStderrWarn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	slog.Warn(msg)
	fmt.Fprintf(consoleErr, "  %s %s\n", warnBadge.Render("[WARN]"), warnText.Render(msg))
}

// PrintTable prints aligned data rows to stdout, with no [INFO]-style prefixes,
// so the output stays greppable. Padding is computed on the plain text and the
// styling is applied afterwards, because ANSI codes would break alignment.
// The first column is highlighted. Color is dropped automatically when stdout
// isn't a TTY, or when SetNoColor is on.
func PrintTable(headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = lipgloss.Width(h)
	}
	for _, r := range rows {
		for i, c := range r {
			if i < len(widths) && lipgloss.Width(c) > widths[i] {
				widths[i] = lipgloss.Width(c)
			}
		}
	}

	printRow := func(cells []string, style func(col int) lipgloss.Style) {
		var b strings.Builder
		b.WriteString("  ")
		for i, c := range cells {
			b.WriteString(style(i).Render(c))
			if i < len(cells)-1 { // no trailing padding on the last column
				b.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(c)+2))
			}
		}
		fmt.Fprintln(consoleOut, b.String())
	}

	printRow(headers, func(int) lipgloss.Style { return headerText })
	for _, r := range rows {
		printRow(r, func(col int) lipgloss.Style {
			if col == 0 {
				return nameText
			}
			return lipgloss.NewStyle()
		})
	}
}
