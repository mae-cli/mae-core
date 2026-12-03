package task

type signalKind string

const (
	SigDispatch signalKind = "dispatch" // manager -> node
	SigToolCall signalKind = "tool_call"
	SigToolRes  signalKind = "tool_result"
	SigAnswer   signalKind = "answer"
	SigApproval signalKind = "approval"
	SigError    signalKind = "error"
)
