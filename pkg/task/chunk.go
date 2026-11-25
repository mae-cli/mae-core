package task

type ChunkType int

const (
	ChunkUnspecified ChunkType = iota
	ChunkToolCall
	ChunkToolResult
	ChunkAnswer
	ChunkApprovalRequest
	ChunkModelLoadStart
	ChunkModelLoadEnd
	ChunkStepStart
	ChunkStepEnd
	ChunkToken
	ChunkRetract
	ChunkThinking
	ChunkAnswerStart
	ChunkStatus // human-readable progress line: classified / placed / tools / plan
)

type Chunk struct {
	NodeID string `json:"node_id,omitempty"`
	TaskID string `json:"task_id,omitempty"`

	Type    ChunkType `json:"type,omitempty"`
	Content string    `json:"content,omitempty"`

	StepName  string `json:"step_name,omitempty"`
	StepKind  string `json:"step_kind,omitempty"`
	StepKey   string `json:"step_key,omitempty"`
	StepError string `json:"step_error,omitempty"`

	Skill string `json:"skill,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Model string `json:"model,omitempty"`
	Error string `json:"error,omitempty"`

	LoadElapsedMs uint64 `json:"load_elapsed_ms,omitempty"`
	LoadError     string `json:"load_error,omitempty"`
}
