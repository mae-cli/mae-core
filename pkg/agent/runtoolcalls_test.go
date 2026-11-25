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

// The repeat kill must apply to calls that never needed approval:
// a non-destructive tool with a nil approver is still counted.
func TestRunToolCallsKillsSecondIdenticalCallWithoutApproval(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "read_file", result: "file contents"})
	sess := reg.NewSession("read_file")
	a := New(nil, "m", RoleChat, reg, nil) // nil approver: fine for non-destructive tools

	calls := []tools.ToolCall{call("read_file", `{"path":"a.txt"}`), call("read_file", `{"path":"a.txt"}`)}
	_, _, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") {
		t.Fatalf("err = %v, want repeat-kill error", err)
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

// A destructive tool that was approved still counts toward the kill:
// approval grants one execution, not immunity from repeat detection.
func TestRunToolCallsKillsRepeatedDestructiveCallAfterApproval(t *testing.T) {
	reg := tools.NewRegistry(stubTool{name: "write_file", destructive: true, result: "written"})
	sess := reg.NewSession("write_file")
	fa := &fakeApprover{dec: Approved} // approves every time
	a := New(nil, "m", RoleChat, reg, fa)

	args := `{"path":"a.txt","content":"v1"}`
	calls := []tools.ToolCall{call("write_file", args), call("write_file", args)}
	_, _, err := a.runToolCalls(context.Background(), sess, calls, newProgressTracker(maxStuckIterations), func(Step) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") {
		t.Fatalf("err = %v, want repeat-kill error even though approved", err)
	}
	if fa.calls != 2 {
		t.Fatalf("approver calls = %d, want 2 (each call is gated)", fa.calls)
	}
}
