package tools

import (
	"context"
	"encoding/json"
)

// Tool names as the model sees them. Define once, use everywhere,
// so a typo is a compile error instead of a silently missing tool.
const (
	NameGetTime       = "get_time"
	NameCreateDir     = "create_dir"
	NameListDir       = "list_dir"
	NameReadFile      = "read_file"
	NameWriteFile     = "write_file"
	NameGrepSearch    = "grep_search"
	NameRunCode       = "run_code"
	NameRunFile       = "run_file"
	NameShellExec     = "shell_exec"
	NameFindTools     = "find_tools"
	NameReplaceInFile = "replace_in_file"
	NameGitStatus     = "git_status"
	NameGitDiff       = "git_diff"
	NameGitLog        = "git_log"
	NameGitCommit     = "git_commit"
)

type ToolScope int

const (
	ToolScopeUnspecified ToolScope = iota
	ToolScopeAll
	ToolScopeNone
	ToolScopeScoped
)

type ToolInfo struct {
	Name        string
	Description string
	Destructive bool
}

type ToolCall struct {
	ID       string           `json:"id,omitempty"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type ToolSpec struct {
	Type     string       `json:"type"`
	Function FunctionSpec `json:"function"`
}

type FunctionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type Tool interface {
	Name() string
	Description() string
	Schema() json.RawMessage // JSON schema for the parameters object
	Destructive() bool       // true => requires HITL approval before Execute
	Execute(ctx context.Context, args json.RawMessage) (string, error)
}
