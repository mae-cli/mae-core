package task

const (
	StatusPending   = "pending"   // registered, no node yet (classify/plan/placement)
	StatusRunning   = "running"   // a node is working on it
	StatusAwaiting  = "awaiting"  // blocked on a user approval
	StatusCompleted = "completed" // terminal: finished successfully
	StatusSkipped   = "skipped"   // phase-only
	StatusFailed    = "failed"    // terminal: errored, aborted or disconnected
	StatusCancelled = "cancelled"
)
