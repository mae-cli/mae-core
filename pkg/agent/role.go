package agent

import (
	"strings"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/tools"
)

// Read-only, side-effect-free. Safe for casual chat
var ChatSafeTools = []string{
	tools.NameGetTime, tools.NameListDir, tools.NameReadFile, tools.NameGrepSearch,
}

// Coding route: safe tools plus file changes and sandboxed execution.
// git_commit is deliberately not offered by default (v0.1 safety): it stays
// registered in the toolset but out of every route until approval/UX matures.
var CoderTools = append(
	append([]string{}, ChatSafeTools...),
	tools.NameCreateDir, tools.NameWriteFile, tools.NameReplaceInFile,
	tools.NameRunFile,
	tools.NameRunCode,
	tools.NameShellExec,
	tools.NameGitStatus, tools.NameGitDiff, tools.NameGitLog,
)

// ToolsForRole derives a plan step's allowed tools from its role, plus
// find_tools so MCP servers stay reachable on demand. The planner never
// picks tools itself.
func ToolsForRole(role string) []string {
	base := ChatSafeTools
	if role == RoleCoder {
		base = CoderTools
	}
	out := append([]string(nil), base...)
	return append(out, tools.NameFindTools)
}

const (
	RoleChat       = "chat"
	RoleClassifier = "classifier"
	RoleCoder      = "coder"
	RoleJudge      = "judge"
	RoleEmbedding  = "embedding"
	RolePlanner    = "planner"
	RoleSummariser = "summariser"
)

// Checks if a model has the necessary capabilities to act in a specific agent role
func SupportsRole(m *node.ModelInfo, role string) bool {
	if m.IsEmbedding {
		return role == RoleEmbedding
	}

	name := strings.ToLower(m.Name)
	family := strings.ToLower(m.Family)
	isCodeModel := strings.Contains(name, "code") || strings.Contains(name, "coder") || strings.Contains(family, "coder")

	switch role {
	case RoleChat, RoleClassifier, RoleSummariser:
		// General text understanding/generation roles
		// Thinking models are capable, though they may add latency if thinking cannot be disabled
		return true

	case RoleCoder:
		// Coding tasks require a code-tuned model or strong tool execution
		return isCodeModel || m.SupportsTools

	case RoleEmbedding:
		return m.IsEmbedding

	case RoleJudge:
		// Judges evaluate/reflect on output; thinking models excel here
		return m.SupportsThinking || m.SupportsTools

	case RolePlanner:
		// Planners require structured function calling or reasoning traces
		return m.SupportsTools || m.SupportsThinking

	default:
		return false
	}
}
