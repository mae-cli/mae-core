package task

type taskEventType string

// Carries the actual transition, not just a "something changed"
// signal — this is what lets consumers react correctly even when multiple
// transitions happen faster than they can poll.
type TaskEvent struct {
	Type   taskEventType
	Signal signalKind
	Task   ActiveTask // always slim (no Steps)
	Step   Step       // only set when Type == TaskStepEvent
	StepID string
	Delta  string
}

const TaskStepEvent taskEventType = "step"

const (
	TaskAdded    taskEventType = "added"
	TaskUpdated  taskEventType = "updated"
	TaskRemoved  taskEventType = "removed"
	TaskSignal   taskEventType = "signal"
	TaskThinking taskEventType = "thinking"
)
