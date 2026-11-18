package agent

const (
	maxIterations      = 15
	maxStuckIterations = 3
)

const (
	StepAnswer          = "answer"
	StepAnswerStart     = "answer_start"
	StepApprovalRequest = "approval_request"
	StepPrompt          = "prompt"
	StepRetract         = "retract"
	StepSandbox         = "sandbox"
	StepThinking        = "thinking"
	StepToken           = "token"
	StepToolCall        = "tool_call"
	StepToolResult      = "tool_result"
)

type Step struct {
	Type    string
	Skill   string
	Content string

	// Sandbox steps (Type == StepSandbox)
	Kind string // "sandbox"
	Key  string // pairs START with END
	Name string // image reference
	Done bool   // false = START, true = END
	Err  string // END only
}
