package models

import "time"

type Plan struct {
	ID             string
	ConversationID string

	Goal   string
	Status string
	Error  string

	CreatedAt  time.Time
	FinishedAt *time.Time
}

type PlanStep struct {
	ID     string
	PlanID string
	NodeID string

	Position     int
	Goal         string
	Role         string
	AllowedTools []string
	DependsOn    []string
	Status       string
	Result       string
	Error        string
	Model        string
	Attempts     int
}

const (
	StepPending = "pending"
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
	StepSkipped = "skipped"
)
