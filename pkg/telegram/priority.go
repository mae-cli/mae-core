package telegram

// Indicates the severity of a notification and controls
// the icon/label shown in the rendered message.
type Priority int

const (
	PriorityInfo Priority = iota
	PriorityWarning
	PriorityCritical
)

func (p Priority) String() string {
	switch p {
	case PriorityWarning:
		return "⚠️ WARN"
	case PriorityCritical:
		return "🚨 CRITICAL"
	default:
		return "ℹ️ INFO"
	}
}
