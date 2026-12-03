package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/tools"
)

type toolLogEntry struct {
	TaskID    string    `json:"task_id"`
	ToolName  string    `json:"tool_name"`
	NodeID    string    `json:"node_id"`
	Status    string    `json:"status"` // "called" | "success" | "failed"
	Timestamp time.Time `json:"timestamp"`
}

// Appends one JSON line per tool call/result to ~/.mae/logs/tool_executions.log.
// Best-effort: failures are logged but never interrupt task execution.
func logToolStep(taskID, toolName, nodeID, status string) {
	maeDir, err := config.GetMaeDir()
	if err != nil {
		log.Printf("tool log: no mae dir: %v", err)
		return
	}
	path := filepath.Join(maeDir, "logs", "tool_executions.log")

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("tool log: open failed: %v", err)
		return
	}
	defer f.Close()

	entry := toolLogEntry{
		TaskID:    taskID,
		ToolName:  toolName,
		NodeID:    nodeID,
		Status:    status,
		Timestamp: time.Now(),
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		log.Printf("tool log: write failed: %v", err)
	}
}

// Runs the agent loop for one task. defaultModel is the node's
// fallback model, used only when the task itself doesn't specify one.
func Execute(t *Spec, stream TaskStream, cfg node.NodeConfig, nodeID string,
	ollamaClient *ollama.Client, approver agent.Approver, mcpTools []tools.Tool) error {
	role := t.TargetRole
	if role == "" {
		role = agent.RoleChat
	}

	model := t.Model
	log.Printf("executing task: '%s' on model: %s\n", t.Goal, model)

	effectiveScope := t.ToolScope
	if effectiveScope == tools.ToolScopeUnspecified {
		if roleCfg, ok := agent.RoleConfigs[role]; ok {
			effectiveScope = roleCfg.DefaultToolScope
		}
	}

	var activeTools []string
	switch effectiveScope {
	case tools.ToolScopeAll:
		activeTools = []string{"*"}
	case tools.ToolScopeScoped:
		activeTools = t.AllowedTools
	default: // ToolScopeNone and anything unknown
		activeTools = nil
	}

	// Only tasks whose tools can write or execute get a workspace. Read-only
	// chat turns (safe tools + find_tools) and MCP-only scopes create nothing
	// on disk.
	toolCfg := cfg
	if needsWorkspace(activeTools) {
		root, err := workspaceRoot(cfg, t)
		if err != nil {
			return err
		}
		if err := tools.EnsureWorkdir(stream.Context(), root); err != nil {
			return fmt.Errorf("prepare workspace: %w", err)
		}
		toolCfg.AllowedRoot = root
	}

	a := agent.New(ollamaClient, model, role, node.DefaultTools(toolCfg, mcpTools...), approver)
	if len(t.MCPServers) > 0 &&
		(slices.Contains(activeTools, tools.NameFindTools) || slices.Contains(activeTools, "*")) {
		a.SetExtraSystem("Prefer built-in tools. External servers (" +
			strings.Join(t.MCPServers, ", ") + ") are reachable via find_tools; search them only when no built-in fits. " +
			"When find_tools enables tools, call the best match immediately — do not search again or reply without calling. " +
			"To list or filter items in an external data source, find_tools with keywords like \"query\" or \"search\" finds the right tool — do not page through results one by one. " +
			"When the user asks for a subset of data (one status, label, date, keyword), pass a filter to the query tool — do not fetch all rows and summarize.")
	}
	a.SetThink(t.Think)
	a.SetThinkBudget(t.ThinkBudget)
	a.SetStream(t.StreamTokens)

	var lastToolErr string
	sendFailed := false
	send := func(res *Chunk) bool {
		if err := stream.Send(res); err != nil {
			sendFailed = true
			return false
		}
		return true
	}

	send(&Chunk{NodeID: nodeID, Model: model, TaskID: t.ID})

	if err := ensureLoaded(stream.Context(), ollamaClient, model, t.ID, nodeID, send); err != nil {
		if !sendFailed {
			_ = stream.Send(&Chunk{Error: err.Error(), Done: true, Model: model, NodeID: nodeID, TaskID: t.ID})
		}
		return err
	}

	onStep := func(s agent.Step) bool {
		switch s.Type {
		case agent.StepAnswer:
			return true

		case agent.StepAnswerStart:
			return send(&Chunk{Type: ChunkAnswerStart, TaskID: t.ID})

		case agent.StepApprovalRequest:
			return send(&Chunk{Type: ChunkApprovalRequest, Skill: s.Skill, Content: s.Content,
				Model: model, NodeID: nodeID, TaskID: t.ID})

		case agent.StepRetract:
			return send(&Chunk{Type: ChunkRetract, TaskID: t.ID})

		case agent.StepSandbox:
			typ := ChunkStepStart
			if s.Done {
				typ = ChunkStepEnd
			}
			return send(&Chunk{Type: typ, StepKind: s.Kind, StepKey: s.Key, StepName: s.Name,
				StepError: s.Err, Model: model, NodeID: nodeID, TaskID: t.ID})

		case agent.StepThinking:
			return send(&Chunk{Type: ChunkThinking, Content: s.Content, TaskID: t.ID})

		case agent.StepToken:
			return send(&Chunk{Type: ChunkToken, Content: s.Content, TaskID: t.ID})

		case agent.StepToolCall:
			logToolStep(t.ID, s.Skill, nodeID, "called")
			return send(&Chunk{Type: ChunkToolCall, Skill: s.Skill, Content: s.Content,
				Model: model, NodeID: nodeID, TaskID: t.ID})

		case agent.StepToolResult:
			reason, failed := agent.ParseToolError(s.Content)
			status := "success"
			if failed {
				status = "failed"
				lastToolErr = reason
			} else {
				lastToolErr = ""
			}
			logToolStep(t.ID, s.Skill, nodeID, status)
			return send(&Chunk{Type: ChunkToolResult, Skill: s.Skill, Content: s.Content,
				Model: model, NodeID: nodeID, TaskID: t.ID})
		}
		return true
	}

	history := t.History
	result, _, err := a.Run(stream.Context(), history, t.Goal, activeTools, onStep)

	if err != nil {
		if !sendFailed {
			_ = stream.Send(&Chunk{Error: err.Error(), Done: true, Model: model, NodeID: nodeID, TaskID: t.ID})
		}
		return err
	}
	if t.Type == TypeExecuteStep && lastToolErr != "" {
		msg := "step ended after a failed tool call: " + truncateRunes(lastToolErr, 400)
		if !sendFailed {
			_ = stream.Send(&Chunk{Error: msg, Done: true, Model: model, NodeID: nodeID, TaskID: t.ID})
		}
		return errors.New(msg)
	}

	return stream.Send(&Chunk{Type: ChunkAnswer, Content: result, Done: true, Model: model, NodeID: nodeID, TaskID: t.ID})
}

// needsWorkspace reports whether any active tool can write to or execute in
// the workspace. "*" needs one; MCP server patterns run server-side and do
// not; read-only built-ins and find_tools do not.
func needsWorkspace(active []string) bool {
	for _, t := range active {
		if t == "*" {
			return true
		}
		if strings.Contains(t, "__") {
			continue
		}
		switch t {
		case tools.NameGetTime, tools.NameListDir, tools.NameReadFile, tools.NameGrepSearch, tools.NameFindTools:
		default:
			return true
		}
	}
	return false
}

// returns the workspace for a task: Spec.Workdir if set,
// else the WorkspaceKey (chat id, else task id). Either way it is a
// sanitised slug confined under AllowedRoot — never the user's repo,
// unless allowed_root itself was pointed at it (guarded at config load).
// A task that needs tools but has neither key fails loudly instead of
// inventing a directory.
func workspaceRoot(cfg node.NodeConfig, t *Spec) (string, error) {
	key := t.Workdir
	if key == "" {
		key = t.WorkspaceKey
	}
	slug := tools.SanitizeSlug(key)
	if slug == "" {
		return "", fmt.Errorf("task %s needs tools but has no Workdir/WorkspaceKey", t.ID)
	}
	return filepath.Join(cfg.AllowedRoot, slug), nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
