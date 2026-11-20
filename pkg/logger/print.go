package logger

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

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

func PrintErr(format string, a ...any) {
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

// Prints aligned data rows to stdout, with no [INFO]-style prefixes,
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
