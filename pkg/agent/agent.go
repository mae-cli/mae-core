package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/tools"
)

// Timeout & approval clock policy (v0.1 contract).
//
// Which clocks exist, and which pause during human approval:
//
//   - Human approval is the only unbounded wait. requireApproval runs on the
//     run's context with no deadline, and no other clock is ticking while the
//     prompt is open, because the tool's execution clock has not started yet.
//     Ctrl-C during approval cancels the whole run (ctx.Err() propagates
//     unwrapped); there is no timeout exception for the wait itself.
//   - The tool-execution clock (toolCallTimeout below) starts only AFTER
//     approval is granted and covers only tool.Execute. Approval time never
//     counts against it. Inside Execute, tools sub-bound themselves:
//     shell 30s (tools/shellexec.go), git 20s (tools/git.go), sandboxed
//     run_code/run_file 30s + 5s wrapper (tools/runner.go), image pull
//     10min (pullTimeout), MCP calls 2min (mcp/callTimeout).
//   - LLM turns (streamTurn) have no per-turn deadline; they are bounded only
//     by the enclosing phase/run context.
//   - Phase clocks: classify 30s (engine/classify.go) and plan 5min covering
//     both planner attempts (engine/plan.go). Classifier and planner run with
//     no tools, so a phase clock can never span an approval wait. Classify
//     failure degrades to DefaultClassification; plan failure falls back to
//     direct execution.
//   - Model warm-up (task/load.go, loadTimeout = 5min) runs on a detached
//     background context so one cancelled task does not fail other tasks
//     sharing the same in-flight load; it is intentionally not cancellable
//     per-run.
//   - The run as a whole has no deadline; only cancellation (Ctrl-C) ends it.
const (
	// Tool-result cap. Default context is 16k tokens (~65k chars), so 16k
	// chars (~4k tokens) per result is safe and keeps large MCP payloads
	// visible instead of silently cut off.
	maxToolResult   = 16000
	toolCallTimeout = 2 * time.Minute
)

// ─────────────────────────────────────────────────────────────────────────────
// Agent: type, constructor, setters
// ─────────────────────────────────────────────────────────────────────────────

type Agent struct {
	// LLM configuration
	ollamaClient *ollama.Client
	modelName    string
	systemMsg    ollama.ChatMessage

	// Capabilities & execution
	tools *tools.Registry

	// Approval state
	approver       Approver
	alwaysApproved map[string]bool

	// Runtime settings
	stream      bool
	think       bool
	thinkBudget int // max streamed thinking tokens per LLM turn; 0 = unlimited
	format      json.RawMessage
	temp        *float64 // role-configured temperature; nil = model default
}

func New(ollamaClient *ollama.Client, modelName string, role string, toolRegistry *tools.Registry, approver Approver) *Agent {
	a := &Agent{
		ollamaClient:   ollamaClient,
		modelName:      modelName,
		systemMsg:      ollama.ChatMessage{Role: "system", Content: BuildSystemPrompt(role)},
		tools:          toolRegistry,
		approver:       approver,
		alwaysApproved: make(map[string]bool),
	}
	if cfg, ok := RoleConfigs[role]; ok {
		a.temp = cfg.Temperature
	}
	return a
}

// Setters
func (a *Agent) SetThink(v bool)             { a.think = v }
func (a *Agent) SetThinkBudget(n int)        { a.thinkBudget = n }
func (a *Agent) SetStream(v bool)            { a.stream = v }
func (a *Agent) SetFormat(f json.RawMessage) { a.format = f }
func (a *Agent) SetExtraSystem(s string) {
	if s != "" {
		a.systemMsg.Content += "\n\n" + s
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Run loop
// ─────────────────────────────────────────────────────────────────────────────

// Executes a goal loop using an isolated, clean message history.
func (a *Agent) Run(ctx context.Context, history []ollama.ChatMessage, goal string, allowedTools []string, onStep func(Step) bool) (string, []ollama.ChatMessage, error) {
	// Per-run tool session: what this run may see and call. Nothing global is mutated.
	sess := a.tools.NewSession(allowedTools...)
	ctx = tools.WithSession(ctx, sess)
	ctx = tools.WithStepReporter(ctx, func(se tools.StepEvent) {
		onStep(Step{Type: StepSandbox, Kind: se.Kind, Key: se.Key, Name: se.Name, Done: se.Done, Err: se.Err})
	})

	msgs := a.prepareMessages(history, goal)
	progress := newProgressTracker(maxStuckIterations)
	emptiedEmpty := false
	lastToolOK := ""

	for {
		if err := ctx.Err(); err != nil {
			return "", msgs, err
		}

		msg, err := a.streamTurn(ctx, sess, msgs, onStep)
		if err != nil {
			return "", msgs, err
		}

		// No tool calls: this is the final answer.
		if len(msg.ToolCalls) == 0 {
			msgs = append(msgs, ollama.ChatMessage{Role: "assistant", Content: msg.Content})
			// Some models end a tool-calling run with an empty message, which
			// would fail the step with "no answer". Nudge once for a final
			// answer; if it is still empty, fall back to the last successful
			// tool result so the work done is not lost.
			if strings.TrimSpace(msg.Content) == "" && hasToolResult(msgs) {
				if !emptiedEmpty {
					emptiedEmpty = true
					msgs = append(msgs, ollama.ChatMessage{Role: "user",
						Content: "You called tools but gave no final answer. Reply with your final answer text now — no tool calls."})
					continue
				}
				if lastToolOK != "" {
					msg.Content = lastToolOK
					msgs[len(msgs)-1].Content = lastToolOK
				}
			}
			onStep(Step{Type: StepAnswer, Content: msg.Content})
			return msg.Content, msgs, nil
		}

		msgs = append(msgs, ollama.ChatMessage{Role: "assistant", ToolCalls: msg.ToolCalls})
		toolMsgs, progressed, err := a.runToolCalls(ctx, sess, msg.ToolCalls, progress, onStep)
		msgs = append(msgs, toolMsgs...) // keep partial results even on abort
		for i := len(toolMsgs) - 1; i >= 0; i-- {
			if toolMsgs[i].Role == "tool" {
				if _, failed := ParseToolError(toolMsgs[i].Content); !failed {
					lastToolOK = toolMsgs[i].Content
					break
				}
			}
		}
		if err != nil {
			return "", msgs, err
		}

		// A successful find_tools must be followed by an actual call, not a
		// text reply — inject a nudge so the run can't stall after discovery.
		if nudge := findToolsNudge(toolMsgs); nudge != "" {
			msgs = append(msgs, ollama.ChatMessage{Role: "user", Content: nudge})
		}

		if err := progress.endTurn(progressed); err != nil {
			return "", msgs, err
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Run helpers
// ─────────────────────────────────────────────────────────────────────────────

// If the last tool result is a successful find_tools, returns a user-message
// nudge forcing the model to call one of the enabled tools next turn.
// Returns "" otherwise.
func findToolsNudge(toolMsgs []ollama.ChatMessage) string {
	for i := len(toolMsgs) - 1; i >= 0; i-- {
		m := toolMsgs[i]
		if m.Role != "tool" {
			continue
		}
		if m.Name != tools.NameFindTools || !strings.Contains(m.Content, "Enabled.") {
			return ""
		}
		var names []string
		for _, line := range strings.Split(m.Content, "\n") {
			if strings.HasPrefix(line, "- ") {
				names = append(names, strings.SplitN(strings.TrimPrefix(line, "- "), ":", 2)[0])
			}
		}
		if len(names) == 0 {
			return ""
		}
		return "find_tools enabled these tools: " + strings.Join(names, ", ") +
			". You MUST call the most relevant one NOW with valid arguments per its input schema. Do not reply with text only."
	}
	return ""
}

// reports whether the conversation already contains a tool result.
func hasToolResult(msgs []ollama.ChatMessage) bool {
	for _, m := range msgs {
		if m.Role == "tool" {
			return true
		}
	}
	return false
}

// Copies history (never mutating the caller's backing array),
// ensures a system message leads, and appends the goal unless it's already last.
func (a *Agent) prepareMessages(history []ollama.ChatMessage, goal string) []ollama.ChatMessage {
	msgs := make([]ollama.ChatMessage, len(history))
	copy(msgs, history)

	if len(msgs) == 0 || msgs[0].Role != "system" {
		msgs = append([]ollama.ChatMessage{a.systemMsg}, msgs...)
	}

	// Avoid double-sending current user prompt
	last := len(msgs) - 1
	if last < 0 || msgs[last].Role != "user" || msgs[last].Content != goal {
		msgs = append(msgs, ollama.ChatMessage{Role: "user", Content: goal})
	}
	return msgs
}

// Performs a single LLM call, forwarding thinking/answer/token
// events to onStep. If onStep returns false the stream is cancelled and
// errStreamClosed is returned.
func (a *Agent) streamTurn(ctx context.Context, sess *tools.Session, msgs []ollama.ChatMessage, onStep func(Step) bool) (ollama.ChatMessage, error) {
	// Recomputed every turn so tools enabled by find_tools (or changed by an
	// MCP reconnect) show up on the next call.
	specs := sess.Specs()
	logOfferedTools(specs)

	llmCtx, cancelLLM := context.WithCancel(ctx)
	defer cancelLLM()

	var streamed, aborted, firstContent = false, false, true
	budgetHit, thinkingChars := false, 0
	abort := func() {
		aborted = true
		cancelLLM()
	}

	h := ollama.StreamHandler{
		OnThinking: func(d string) {
			thinkingChars += len(d)
			if thinkExceedsBudget(a.thinkBudget, thinkingChars) {
				budgetHit = true
				abort() // stop generation; caller may retry with think off
				return
			}
			if !onStep(Step{Type: StepThinking, Content: d}) {
				abort()
			}
		},
		OnContent: func(d string) {
			if firstContent {
				firstContent = false
				if !onStep(Step{Type: StepAnswerStart}) {
					abort()
					return
				}
			}
			if a.stream {
				streamed = true
				if !onStep(Step{Type: StepToken, Content: d}) {
					abort()
				}
			}
		},
	}

	msg, err := a.ollamaClient.ChatStream(llmCtx, a.modelName, msgs, specs, a.ollamaClient.Options(a.temp), a.think, a.format, h)
	if err != nil {
		switch {
		case budgetHit:
			return msg, ErrThinkBudget
		case aborted:
			return msg, errStreamClosed
		case ctx.Err() != nil:
			return msg, ctx.Err()
		default:
			return msg, fmt.Errorf("llm call failed: %w", err)
		}
	}

	// This turn ends in tool calls, so whatever was streamed was narration.
	if len(msg.ToolCalls) > 0 && streamed {
		onStep(Step{Type: StepRetract})
	}
	return msg, nil
}

// Executes each call in order, reporting steps and building the
// tool-role messages. It returns whatever messages were produced so far even
// when it errors, and whether any call produced a result not seen before.
func (a *Agent) runToolCalls(ctx context.Context, sess *tools.Session, calls []tools.ToolCall, progress *progressTracker, onStep func(Step) bool) ([]ollama.ChatMessage, bool, error) {
	out := make([]ollama.ChatMessage, 0, len(calls))
	progressed := false

	for _, call := range calls {
		name := call.Function.Name

		// Repeat detection runs before execution: the 2nd identical call
		// (same tool + same args) is not executed again but answered with a
		// nudge so the model can recover; the 3rd identical call fails the
		// step. Every call is counted, whether or not it needed approval.
		n, oerr := progress.observe(name, call.Function.Arguments)
		if oerr != nil {
			return out, progressed, oerr
		}

		// Announce every attempted call exactly once, before any gating, so a
		// call that fails early (unknown tool, approval error) still has a
		// matching call event and the caller's call/result counts stay paired.
		if !onStep(Step{Type: StepToolCall, Skill: name, Content: string(call.Function.Arguments)}) {
			return out, progressed, errStreamClosed
		}

		var result string
		if n == 2 {
			result = FormatToolError(fmt.Sprintf("you already called %s with exactly these arguments (call #2); do not repeat it — change your approach or report the failure plainly", name))
		} else {
			var err error
			result, err = a.executeTool(ctx, sess, call, onStep)
			if errors.Is(err, errStreamClosed) || errors.Is(err, errUserRejected) {
				return out, progressed, err
			}
			if err != nil {
				result = FormatToolError(err.Error())
			}
		}
		result = truncate(result)
		progressed = true

		if !onStep(Step{Type: StepToolResult, Skill: name, Content: result}) {
			return out, progressed, errStreamClosed
		}

		out = append(out, ollama.ChatMessage{Role: "tool", Content: result, Name: name})
	}
	return out, progressed, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Tool execution & approval policy
// ─────────────────────────────────────────────────────────────────────────────

// Validates policy and dispatches tool execution.
func (a *Agent) executeTool(ctx context.Context, sess *tools.Session, call tools.ToolCall, onStep func(Step) bool) (string, error) {
	toolName := call.Function.Name
	toolArgs := call.Function.Arguments

	tool, ok := sess.Get(toolName)
	if !ok {
		return "", fmt.Errorf("unknown tool %q", toolName)
	}

	// If it requires approval, gate it FIRST (blocks here until user types 'y')
	if tool.Destructive() {
		if err := a.requireApproval(ctx, toolName, toolArgs, true); err != nil {
			return "", err
		}
	}

	// Execute with timeout
	execCtx, cancel := context.WithTimeout(ctx, toolCallTimeout)
	defer cancel()
	return tool.Execute(execCtx, toolArgs)
}

// Gates a destructive tool behind the approver. It returns nil
// if the call may proceed. destructive=true calls are never
// remembered as "always", regardless of what the approver returns.
func (a *Agent) requireApproval(ctx context.Context, toolName string, toolArgs json.RawMessage, destructive bool) error {
	if a.approver == nil {
		return fmt.Errorf("cannot execute destructive tool %q: no approver available on this node", toolName)
	}
	if a.alwaysApproved[toolName] {
		return nil
	}

	// Approval waits on a human, so it uses the run's ctx with no tool timeout.
	// Args are passed raw; each approver formats them for its own UI.
	decision, err := a.approver.Approve(ctx, ApprovalRequest{
		ToolName:    toolName,
		Args:        string(toolArgs),
		Destructive: destructive,
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err() // Ctrl-C at the prompt: propagate cancellation unwrapped
		}
		return fmt.Errorf("approval request failed: %w", err)
	}

	switch decision {
	case Rejected:
		return errUserRejected
	case ApprovedAlways:
		// "always" must not cover destructive calls (commits, deletes,
		// shell): only non-destructive tools are remembered.
		if !destructive {
			a.alwaysApproved[toolName] = true
		}
	}
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Utilities
// ─────────────────────────────────────────────────────────────────────────────

// reports whether streamed thinking chars (~4 chars per
// token, same estimate as engine.estimateTokens) have passed the token
// budget. budget <= 0 means unlimited.
func thinkExceedsBudget(budgetTokens, thinkingChars int) bool {
	if budgetTokens <= 0 {
		return false
	}
	return thinkingChars/4 > budgetTokens
}

// Caps tool output so a large MCP/file payload can't blow out the
// context. It cuts on a rune boundary so multi-byte characters aren't split.
func truncate(s string) string {
	if len(s) <= maxToolResult {
		return s
	}
	n := maxToolResult
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + fmt.Sprintf("\n…[truncated %d bytes — narrow your query or filter to get a smaller, complete result]", len(s)-n)
}

func logOfferedTools(specs []tools.ToolSpec) {
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Function.Name)
	}
	log.Printf("agent: offering %d tools: %v", len(names), names)
}
