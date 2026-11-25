package task

import (
	"encoding/json"

	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/tools"
)

type Type int

const (
	TypeUnspecified Type = iota
	TypeChat
	TypePlan
	TypeGenerate
	TypeClassify
	TypeExecuteStep
	TypeEmbed
	TypeRerank
)

type Spec struct {
	ID           string
	ChatID       string
	ParentStepID string

	Goal       string
	Model      string
	TargetRole string
	Category   string
	Type       Type

	MCPServers            []string
	AllowedTools          []string
	ToolScope             tools.ToolScope
	RequiresCodeExecution bool

	Workdir      string
	WorkspaceKey string // groups runs that must share files (chat id, else task id)
	History      []ollama.ChatMessage

	StreamTokens bool
	Think        bool
	ThinkBudget  int // max streamed thinking tokens for this task; 0 = unlimited
	Format       json.RawMessage
}
