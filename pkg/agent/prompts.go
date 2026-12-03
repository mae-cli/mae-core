package agent

import (
	"github.com/mae-cli/mae-core/pkg/tools"
)

// Base identity shared across all worker/chat prompts
const baseSystemHeader = `You are MAE (Multi-Agent Engine), an AI system that connects nodes across a network.`

const chatToolRules = `
	When the user greets you or makes small talk, respond conversationally, like a friendly assistant.
	When the user asks for something one of your tools can provide, call that tool, then answer using its result.
`

// Use a fetch-style tool (e.g. an MCP server's "<server>__fetch") when it has one
const webToolHint = `
	Web access:
	- Code run via '` + tools.NameRunCode + `' has no network, but that does not limit your other tools.
	- If you have a tool that fetches URLs (its name ends in "fetch"), call it whenever the user gives a URL. Never say you lack network access when such a tool is available.
`

// Included ONLY when a step has active tools
const toolGuardrails = `
	Tool Calling Rules:
	- Only call a tool when the task requires code execution, file access, or system state.
	- Greetings, small talk, opinions, and simple questions get a direct text reply with no tool call.
	- Never call '` + tools.NameListDir + `' or '` + tools.NameReadFile + `' if the target file path is already given.
	- To run files, call '` + tools.NameRunFile + `'. Pass the file location in 'path'.
	- To run code, call '` + tools.NameRunCode + `'. Pass a script in 'code'.
	- Use '` + tools.NameWriteFile + `' only when creating a new file and '` + tools.NameReplaceInFile + `' when modifying them.
	- Don't create extra files or directories unless the task requires them.

	Execution Safety:
	- Code run via '` + tools.NameRunCode + `' is sandboxed with no network and a read-only workspace.
`

// Resolves the full prompt string for a given role
func BuildSystemPrompt(role string) string {
	if cfg, ok := RoleConfigs[role]; ok && cfg.BuildPrompt != nil {
		return cfg.BuildPrompt()
	}
	// Fallback to chat role prompt
	return RoleConfigs[RoleChat].BuildPrompt()
}
