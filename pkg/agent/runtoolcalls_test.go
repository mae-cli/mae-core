package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mae-cli/mae-core/pkg/tools"
)

type stubTool struct {
	name        string
	destructive bool
	result      string
}

func (s stubTool) Name() string            { return s.name }
func (s stubTool) Description() string     { return "stub" }
func (s stubTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (s stubTool) Destructive() bool       { return s.destructive }
func (s stubTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return s.result, nil
}

func call(name, args string) tools.ToolCall {
	return tools.ToolCall{Function: tools.ToolCallFunction{Name: name, Arguments: json.RawMessage(args)}}
}

// The repeat policy must apply to calls that never needed approval:
// a non-destructive tool with a nil approver is still counted. The 2nd
// identical call is nudged (tool-error result, not re-executed); the 3rd kills.
func TestRunToolCallsNudgesSecondIdenticalCallWithoutApproval(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "read_file", result: "file contents"})
	sess := reg.NewSession("read_file")
	a := New(nil, "m", RoleChat, reg, nil) // nil approver: fine for non-destructive tools

	args := `{"path":"a.txt"}`
	calls := []tools.ToolCall{call("read_file", args), call("read_file", args)}
	msgs, progressed, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err != nil {
		t.Fatalf("2nd identical call must not kill: %v", err)
	}
	if !progressed || len(msgs) != 2 {
		t.Fatalf("progressed=%v msgs=%d, want true and 2", progressed, len(msgs))
	}
	if msgs[0].Content != "file contents" {
		t.Fatalf("1st call should execute normally, got %q", msgs[0].Content)
	}
	if reason, failed := ParseToolError(msgs[1].Content); !failed || !strings.Contains(reason, "already called read_file") {
		t.Fatalf("2nd call should be a nudge tool-error, got %q (failed=%v reason=%q)", msgs[1].Content, failed, reason)
	}
}

func TestRunToolCallsKillsThirdIdenticalCall(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "read_file", result: "x"})
	sess := reg.NewSession("read_file")
	a := New(nil, "m", RoleChat, reg, nil)

	args := `{"path":"a.txt"}`
	calls := []tools.ToolCall{call("read_file", args), call("read_file", args), call("read_file", args)}
	_, _, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") {
		t.Fatalf("err = %v, want repeat-kill error on the 3rd identical call", err)
	}
}

// Every attempted call must emit exactly one StepToolCall before its
// StepToolResult, including calls that fail before execution (e.g. unknown
// tool), so the UI's "N of M tool calls failed" can never show M=0.
func TestRunToolCallsEmitsCallEventForFailedCalls(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "read_file", result: "x"})
	sess := reg.NewSession("read_file") // hallucinated tool stays unknown
	a := New(nil, "m", RoleChat, reg, nil)

	calls := []tools.ToolCall{call("read_file", `{"path":"a.txt"}`), call("ghost__tool", `{}`)}
	var events []string
	onStep := func(s Step) bool {
		if s.Type == StepToolCall || s.Type == StepToolResult {
			events = append(events, s.Type+":"+s.Skill)
		}
		return true
	}
	msgs, _, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), onStep)
	if err != nil {
		t.Fatalf("unknown tool must not abort the run: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("msgs = %d, want 2 (one result per call)", len(msgs))
	}
	want := []string{"tool_call:read_file", "tool_result:read_file", "tool_call:ghost__tool", "tool_result:ghost__tool"}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", events, want)
	}
	if reason, failed := ParseToolError(msgs[1].Content); !failed || !strings.Contains(reason, "unknown tool") {
		t.Fatalf("2nd result should be an unknown-tool error, got %q", msgs[1].Content)
	}
}

func TestRunToolCallsDistinctCallsPass(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "read_file", result: "x"})
	sess := reg.NewSession("read_file")
	a := New(nil, "m", RoleChat, reg, nil)

	calls := []tools.ToolCall{call("read_file", `{"path":"a.txt"}`), call("read_file", `{"path":"b.txt"}`)}
	msgs, progressed, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err != nil {
		t.Fatalf("distinct calls errored: %v", err)
	}
	if !progressed || len(msgs) != 2 {
		t.Fatalf("progressed=%v msgs=%d, want true and 2", progressed, len(msgs))
	}
}

// A destructive tool that was approved still counts toward repeat
// detection: approval grants one execution, and repeats are nudged/killed
// before any further approval prompt.
func TestRunToolCallsKillsRepeatedDestructiveCallAfterApproval(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "write_file", destructive: true, result: "written"})
	sess := reg.NewSession("write_file")
	fa := &fakeApprover{dec: Approved} // approves every time
	a := New(nil, "m", RoleChat, reg, fa)

	args := `{"path":"a.txt","content":"v1"}`
	calls := []tools.ToolCall{call("write_file", args), call("write_file", args), call("write_file", args)}
	_, _, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") {
		t.Fatalf("err = %v, want repeat-kill error on the 3rd identical call", err)
	}
	if fa.calls != 1 {
		t.Fatalf("approver calls = %d, want 1 (repeats are nudged/killed before approval)", fa.calls)
	}
}
