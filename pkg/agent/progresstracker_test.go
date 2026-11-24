package agent

import (
	"strings"
	"testing"
)

func TestProgressTrackerDetectsRepeats(t *testing.T) {
	p := newProgressTracker(3)

	res, fresh := p.observe("run_code", []byte(`{"code":"1+1"}`), "2")
	if !fresh || res != "2" {
		t.Fatalf("first observation: (%q, %v)", res, fresh)
	}

	// identical call + identical result = no progress, with a nudge
	res, fresh = p.observe("run_code", []byte(`{"code":"1+1"}`), "2")
	if fresh {
		t.Fatal("identical repeat must not count as progress")
	}
	if !strings.Contains(res, "already returned this identical result") {
		t.Fatalf("nudge missing: %q", res)
	}

	// same call, different result (e.g. after an edit) IS progress
	_, fresh = p.observe("run_code", []byte(`{"code":"1+1"}`), "3")
	if !fresh {
		t.Fatal("same call with a new result is legitimate progress")
	}
}

func TestProgressTrackerStuckLimit(t *testing.T) {
	p := newProgressTracker(3)
	p.observe("t", []byte("a"), "r")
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
