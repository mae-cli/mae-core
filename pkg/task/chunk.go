package task

// Chunk stream protocol contract (v0.1).
//
// A task execution is one ordered stream of Chunk values from the worker
// (task.Execute) through the engine to the client. Every consumer
// (engine.consume, chat.run, cmd/turn) and mae-cluster's future gRPC
// transport must preserve these semantics.
//
// Envelope: the first chunk may be a bare Chunk (Type == ChunkUnspecified)
// carrying only NodeID/Model/TaskID — a placement announcement. NodeID,
// Model and TaskID may ride on any chunk.
//
// Deltas (append to a buffer, in arrival order):
//   - ChunkToken: one delta of answer text; append to the answer buffer
//     opened by the most recent ChunkAnswerStart.
//   - ChunkThinking: one delta of model reasoning; append to a separate
//     thinking buffer, never mixed into the answer.
//   - ChunkRetract: empty Content; discard all ChunkToken deltas received
//     since the last ChunkAnswerStart (sent when streamed narration turns
//     out to belong to a tool-call turn or a failed plan attempt).
//
// Complete (replace, never concatenate):
//   - ChunkAnswer: Content is the complete answer for this stream. It
//     replaces any buffered answer/tokens, and an empty Content must not
//     overwrite a previous one. Producers send at most one ChunkAnswer per
//     stream and it is terminal (Done == true); a duplicated ChunkAnswer
//     must not concatenate — last non-empty wins.
//
// Single events (self-contained, no accumulation):
//   - ChunkToolCall / ChunkToolResult: Skill + Content; each result follows
//     its call (matched by Skill, in order).
//   - ChunkApprovalRequest: Skill + Content describe the pending call. The
//     approve/deny decision travels out-of-band through the approver and is
//     never sent as a chunk.
//   - ChunkModelLoadStart / ChunkModelLoadEnd: Model + LoadElapsedMs /
//     LoadError; they bracket a cold model load and precede any token,
//     thinking or tool event for that model.
//   - ChunkStepStart / ChunkStepEnd: StepName/StepKind/StepKey (plus
//     StepError on end) for sub-steps such as sandbox setup.
//   - ChunkStatus: Content is one human-readable progress line (classified,
//     placed, tools offered, plan).
//   - ChunkAnswerStart: opens a fresh answer buffer; precedes the answer's
//     ChunkToken deltas.
//
// Terminal: any chunk with Done == true or Error != "" terminates the
// stream; the producer sends nothing after it and then closes the stream
// (EOF). Error != "" means failure. Done with Type == ChunkAnswer carries
// the final answer and means success. ChunkModelLoadEnd with Done == true is
// also terminal (load-only sub-streams).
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
