package task

import (
	"fmt"
	"time"
	"unicode/utf8"
)

var noPersistOutput = map[string]bool{
	"read_file": true,
}

const clipMarkerReserve = 48

const (
	maxStepsPerTask = 300
	maxStepText     = 8192 * 4
	maxStepError    = 2048
)

const (
	StepPhase      = "phase"
	StepGenerating = "generating"
	StepToolCall   = "tool_call"
	StepModelLoad  = "model_load"
	StepOutput     = "output"
)

// JSON matches the frontend TaskStep.
type Step struct {
	ID       string `json:"id"`
	NodeID   string `json:"node_id,omitempty"`
	ParentID string `json:"parent_id,omitempty"` // phase id, set in stage 3

	Name   string `json:"name"` // tool name, phase name...
	Model  string `json:"model,omitempty"`
	Type   string `json:"type"`            // generating | tool_call | approval | output | phase
	Stage  string `json:"stage,omitempty"` // generating steps only: processing | thinking | answering
	Status string `json:"status"`

	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`

	Truncated bool   `json:"truncated,omitempty"`
	Thinking  string `json:"thinking,omitempty"`

	StartTime time.Time  `json:"start_time"`
	EndTime   *time.Time `json:"end_time,omitempty"`
}

func (s *Step) clipText() {
	var a, b, c bool
	s.Input, a = clip(s.Input, maxStepText)
	s.Output, b = clip(s.Output, maxStepText)
	s.Error, c = clip(s.Error, maxStepError)
	s.Truncated = s.Truncated || a || b || c
}

// Keeps the head and tail of s within roughly n bytes, cutting only on
// rune boundaries and leaving a marker where the middle was removed.
func clip(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	budget := max(n-clipMarkerReserve, 0)
	head := budget * 3 / 4
	tail := budget - head

	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	t := len(s) - tail
	for t < len(s) && !utf8.RuneStart(s[t]) {
		t++
	}
	return fmt.Sprintf("%s\n…[%d bytes omitted]…\n%s", s[:head], t-head, s[t:]), true
}
