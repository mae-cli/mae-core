package agent

import (
	"strings"
	"testing"
)

func TestObserveKillsSecondIdenticalCall(t *testing.T) {
	p := newProgressTracker(3)

	if err := p.observe("run_code", []byte(`{"code":"1+1"}`)); err != nil {
		t.Fatalf("first call: %v", err)
	}
	// 2nd identical call (same tool + same args) fails, whatever the result was
	err := p.observe("run_code", []byte(`{"code":"1+1"}`))
	if err == nil || !strings.Contains(err.Error(), "repeated identical call") {
		t.Fatalf("2nd identical call err = %v, want repeat-kill error", err)
	}
	if !strings.Contains(err.Error(), "run_code") {
		t.Fatalf("error should name the tool: %v", err)
	}

	// different args = a fresh call
	if err := p.observe("run_code", []byte(`{"code":"2+2"}`)); err != nil {
		t.Fatalf("different args: %v", err)
	}
	// different tool, same args = a fresh call
	if err := p.observe("read_file", []byte(`{"code":"1+1"}`)); err != nil {
		t.Fatalf("different tool: %v", err)
	}
}

func TestObserveCountsAcrossTurns(t *testing.T) {
	p := newProgressTracker(3)
	args := []byte(`{"path":"a.txt"}`)
	if err := p.observe("read_file", args); err != nil {
		t.Fatal(err)
	}
	// a full turn boundary does not reset the repeat count
	if err := p.endTurn(true); err != nil {
		t.Fatal(err)
	}
	if err := p.observe("read_file", args); err == nil {
		t.Fatal("repeat in a later turn must still kill")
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
