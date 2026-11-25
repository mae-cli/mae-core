package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func newTerminalApprover(input string, out *bytes.Buffer) *TerminalApprover {
	return NewTerminalApprover(bufio.NewReader(strings.NewReader(input)), out)
}

func TestTerminalApproverDestructiveNeverOffersAlways(t *testing.T) {
	var out bytes.Buffer
	ap := newTerminalApprover("a\ny\n", &out)
	req := ApprovalRequest{ToolName: "git_commit", Args: `{"message":"x"}`, Destructive: true}

	// "[a]lways" must not be offered for a destructive call
	d, err := ap.Approve(context.Background(), req)
	if err != nil || d != Rejected {
		t.Fatalf("typing 'a' on a destructive prompt = (%v, %v), want Rejected (fail closed)", d, err)
	}
	if strings.Contains(out.String(), "[a]lways") {
		t.Fatalf("destructive prompt offered [a]lways:\n%s", out.String())
	}

	// and it must NOT have been remembered: the next call prompts again
	out.Reset()
	d, err = ap.Approve(context.Background(), req)
	if err != nil || d != Approved {
		t.Fatalf("second call after 'a' = (%v, %v), want Approved from explicit 'y'", d, err)
	}
	if !strings.Contains(out.String(), "Allow?") {
		t.Fatalf("second destructive call should still prompt:\n%s", out.String())
	}
}

func TestTerminalApproverNonDestructiveAlways(t *testing.T) {
	var out bytes.Buffer
	ap := newTerminalApprover("a\n", &out) // only one line: second call must not read input
	req := ApprovalRequest{ToolName: "read_file", Args: `{"path":"a.txt"}`}

	d, err := ap.Approve(context.Background(), req)
	if err != nil || d != ApprovedAlways {
		t.Fatalf("first = (%v, %v), want ApprovedAlways", d, err)
	}
	if !strings.Contains(out.String(), "[a]lways") {
		t.Fatalf("non-destructive prompt should offer [a]lways:\n%s", out.String())
	}

	out.Reset()
	d, err = ap.Approve(context.Background(), req)
	if err != nil || d != Approved {
		t.Fatalf("remembered call = (%v, %v), want Approved without prompting", d, err)
	}
	if strings.Contains(out.String(), "Allow?") {
		t.Fatalf("remembered call should not prompt again:\n%s", out.String())
	}
}

func TestTerminalApproverBasicAnswers(t *testing.T) {
	cases := []struct {
		input string
		want  Decision
	}{
		{"y\n", Approved},
		{"YES\n", Approved},
		{"n\n", Rejected},
		{"garbage\n", Rejected},
		{"", Rejected}, // EOF fails closed
	}
	for _, c := range cases {
		var out bytes.Buffer
		ap := newTerminalApprover(c.input, &out)
		d, err := ap.Approve(context.Background(), ApprovalRequest{ToolName: "read_file", Args: `{}`})
		if c.input == "" && err == nil {
			t.Fatalf("EOF should return an error, got decision %v", d)
		}
		if d != c.want {
			t.Errorf("input %q = %v, want %v", c.input, d, c.want)
		}
	}
}

func TestTerminalApproverResolveNeverAlways(t *testing.T) {
	var out bytes.Buffer
	ap := newTerminalApprover("", &out)

	// no pending request
	if ap.Resolve("nope", "approved") {
		t.Fatal("Resolve on unknown token should be false")
	}

	// remote answers can approve once but never "always"
	done := make(chan Decision, 1)
	ap.pmu.Lock()
	ap.pending["tok"] = done
	ap.pmu.Unlock()

	if !ap.Resolve("tok", "approved") {
		t.Fatal("Resolve should deliver the decision")
	}
	if d := <-done; d != Approved {
		t.Fatalf("remote decision = %v, want Approved (never ApprovedAlways)", d)
	}
	// token is single-use
	if ap.Resolve("tok", "approved") {
		t.Fatal("token must be single-use")
	}
}

// -----------------------------------------------------------------------------
// Agent-side gate: requireApproval
// -----------------------------------------------------------------------------

type fakeApprover struct {
	calls   int
	dec     Decision
	lastReq ApprovalRequest
}

func (f *fakeApprover) Approve(ctx context.Context, req ApprovalRequest) (Decision, error) {
	f.calls++
	f.lastReq = req
	return f.dec, nil
}

func TestRequireApprovalNeverRemembersDestructive(t *testing.T) {
	fa := &fakeApprover{dec: ApprovedAlways} // even if the approver says "always"
	a := New(nil, "m", RoleChat, nil, fa)

	args := json.RawMessage(`{"message":"commit"}`)
	if err := a.requireApproval(context.Background(), "git_commit", args, true); err != nil {
		t.Fatal(err)
	}
	if err := a.requireApproval(context.Background(), "git_commit", args, true); err != nil {
		t.Fatal(err)
	}
	if fa.calls != 2 {
		t.Fatalf("destructive tool: approver called %d times, want 2 (never remembered)", fa.calls)
	}
	if !fa.lastReq.Destructive {
		t.Fatal("ApprovalRequest must carry Destructive=true so UIs can hide [a]lways")
	}
}

func TestRequireApprovalRemembersNonDestructive(t *testing.T) {
	fa := &fakeApprover{dec: ApprovedAlways}
	a := New(nil, "m", RoleChat, nil, fa)

	args := json.RawMessage(`{"path":"a.txt"}`)
	if err := a.requireApproval(context.Background(), "read_file", args, false); err != nil {
		t.Fatal(err)
	}
	if err := a.requireApproval(context.Background(), "read_file", args, false); err != nil {
		t.Fatal(err)
	}
	if fa.calls != 1 {
		t.Fatalf("non-destructive tool: approver called %d times, want 1 (remembered)", fa.calls)
	}
	if fa.lastReq.Destructive {
		t.Fatal("non-destructive request must carry Destructive=false")
	}
}

func TestRequireApprovalRejectedAndNoApprover(t *testing.T) {
	fa := &fakeApprover{dec: Rejected}
	a := New(nil, "m", RoleChat, nil, fa)
	err := a.requireApproval(context.Background(), "shell_exec", json.RawMessage(`{}`), true)
	if !errors.Is(err, errUserRejected) {
		t.Fatalf("err = %v, want errUserRejected", err)
	}

	a2 := New(nil, "m", RoleChat, nil, nil)
	if err := a2.requireApproval(context.Background(), "shell_exec", json.RawMessage(`{}`), true); err == nil {
		t.Fatal("nil approver must error (fail closed)")
	}

	// DenyApprover fails closed
	a3 := New(nil, "m", RoleChat, nil, DenyApprover{})
	if err := a3.requireApproval(context.Background(), "write_file", json.RawMessage(`{}`), true); !errors.Is(err, errUserRejected) {
		t.Fatalf("DenyApprover err = %v, want errUserRejected", err)
	}
}

func TestAutoApproveApprovesDestructiveEveryTime(t *testing.T) {
	// scripted runs: every destructive call is approved once, never remembered
	// as "always" (so the approver is consulted each time and the audit log fires)
	a := New(nil, "m", RoleChat, nil, AutoApprove{})
	args := json.RawMessage(`{"path":"a.txt"}`)
	for i := 0; i < 3; i++ {
		if err := a.requireApproval(context.Background(), "write_file", args, true); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	if len(a.alwaysApproved) != 0 {
		t.Fatalf("auto-approve must never be remembered as always: %v", a.alwaysApproved)
	}
}

func TestRequireApprovalPropagatesCancellationUnwrapped(t *testing.T) {
	// Ctrl-C while waiting at the approval prompt: the error must be
	// context.Canceled itself, not "approval request failed: context canceled"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := New(nil, "m", RoleChat, nil, AutoApprove{})
	err := a.requireApproval(ctx, "write_file", json.RawMessage(`{}`), true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if strings.Contains(err.Error(), "approval request failed") {
		t.Fatalf("cancellation must not be wrapped: %v", err)
	}
}
