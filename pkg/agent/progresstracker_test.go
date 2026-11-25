package agent

import (
	"strings"
	"testing"
)

func TestObserveNudgesSecondKillsThirdIdenticalCall(t *testing.T) {
	p := newProgressTracker(3)

	n, err := p.observe("run_code", []byte(`{"code":"1+1"}`))
	if err != nil || n != 1 {
		t.Fatalf("first call: n=%d err=%v, want 1/nil", n, err)
	}
	// 2nd identical call (same tool + same args) is a nudge, not a kill
	n, err = p.observe("run_code", []byte(`{"code":"1+1"}`))
	if err != nil || n != 2 {
		t.Fatalf("2nd identical call: n=%d err=%v, want 2/nil (nudge)", n, err)
	}
	// 3rd identical call fails the step
	n, err = p.observe("run_code", []byte(`{"code":"1+1"}`))
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") || n != 3 {
		t.Fatalf("3rd identical call: n=%d err=%v, want 3/repeat-kill error", n, err)
	}
	if !strings.Contains(err.Error(), "run_code") {
		t.Fatalf("error should name the tool: %v", err)
	}

	// different args = a fresh call
	if n, err := p.observe("run_code", []byte(`{"code":"2+2"}`)); err != nil || n != 1 {
		t.Fatalf("different args: n=%d err=%v, want 1/nil", n, err)
	}
	// different tool, same args = a fresh call
	if n, err := p.observe("read_file", []byte(`{"code":"1+1"}`)); err != nil || n != 1 {
		t.Fatalf("different tool: n=%d err=%v, want 1/nil", n, err)
	}
}

func TestObserveCanonicalisesJSONKeyOrder(t *testing.T) {
	p := newProgressTracker(3)
	if n, err := p.observe("run_code", []byte(`{"code":"1+1","lang":"py"}`)); err != nil || n != 1 {
		t.Fatalf("first: n=%d err=%v", n, err)
	}
	// same args, different key order: still the same call -> nudge on 2nd
	if n, err := p.observe("run_code", []byte(`{"lang":"py","code":"1+1"}`)); err != nil || n != 2 {
		t.Fatalf("reordered keys: n=%d err=%v, want 2/nil (nudge)", n, err)
	}
	if _, err := p.observe("run_code", []byte(`{"code":"1+1","lang":"py"}`)); err == nil {
		t.Fatal("3rd identical call (any key order) must kill")
	}
}

func TestObserveCountsAcrossTurns(t *testing.T) {
	p := newProgressTracker(3)
	args := []byte(`{"path":"a.txt"}`)
	if _, err := p.observe("read_file", args); err != nil {
		t.Fatal(err)
	}
	// a full turn boundary does not reset the repeat count
	if err := p.endTurn(true); err != nil {
		t.Fatal(err)
	}
	if n, err := p.observe("read_file", args); err != nil || n != 2 {
		t.Fatalf("repeat in a later turn: n=%d err=%v, want 2/nil (nudge)", n, err)
	}
	if _, err := p.observe("read_file", args); err == nil {
		t.Fatal("third repeat in a later turn must still kill")
	}
}

func TestProgressTrackerStuckLimit(t *testing.T) {
	p := newProgressTracker(3)
	if err := p.endTurn(false); err != nil {
		t.Fatalf("first no-progress turn: %v", err)
	}
	if err := p.endTurn(false); err != nil {
		t.Fatalf("second no-progress turn: %v", err)
	}
	if err := p.endTurn(false); err == nil {
		t.Fatal("third consecutive no-progress turn must error")
	}

	// progress resets the counter
	p2 := newProgressTracker(3)
	p2.endTurn(false)
	p2.endTurn(false)
	if err := p2.endTurn(true); err != nil {
		t.Fatal(err)
	}
	if err := p2.endTurn(false); err != nil {
		t.Fatalf("counter should have reset: %v", err)
	}
}
