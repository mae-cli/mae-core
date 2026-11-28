package logger

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

var (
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

// Formats and styles text in a muted tone.
func Dim(format string, a ...any) string {
	msg := fmt.Sprintf(format, a...)
	return dimText.Render(msg)
}
