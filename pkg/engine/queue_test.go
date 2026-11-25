package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mae-cli/mae-core/pkg/dispatch"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
)

type queueFakeNodes struct {
	mu      sync.Mutex
	results []placement.Result
	calls   int
}

func (f *queueFakeNodes) SetSelf(*node.Snapshot)    {}
func (f *queueFakeNodes) ListWorkers() []*node.Node { return nil }
func (f *queueFakeNodes) PickWorkerForStep(task.StepRequirements) placement.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.calls
	f.calls++
	if i >= len(f.results) {
		i = len(f.results) - 1
	}
	return f.results[i]
}

func queueEngine(n dispatch.NodeSet) *Engine {
	return &Engine{nodes: n, placementWake: make(chan struct{}, 1), placementRetry: time.Millisecond}
}

var queueOK = placement.Result{
	Reason:    placement.PlacementOK,
	Node:      &node.Node{ID: "n1", Snapshot: &node.Snapshot{}},
	ModelName: "m:1b",
}

func TestPickQueuedRetriesUntilFit(t *testing.T) {
	fake := &queueFakeNodes{results: []placement.Result{
		{Reason: placement.NoFitMemory},
		{Reason: placement.NoFitMemory},
		queueOK,
	}}
	e := queueEngine(fake)
	var notes []string
	r, err := e.pickQueued(context.Background(), task.StepRequirements{},
		func(s string) { notes = append(notes, s) }, "task t1")
	if err != nil || r.Reason != placement.PlacementOK {
		t.Fatalf("r=%v err=%v, want ok", r.Reason, err)
	}
	if fake.calls != 3 {
		t.Fatalf("calls=%d, want 3 (two transient misses then ok)", fake.calls)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "queued") {
		t.Fatalf("notify = %v, want one queued message", notes)
	}
}

func TestPickQueuedPermanentReasonFailsFast(t *testing.T) {
	fake := &queueFakeNodes{results: []placement.Result{{Reason: placement.NoMatchingModel}}}
	e := queueEngine(fake)
	notified := false
	r, err := e.pickQueued(context.Background(), task.StepRequirements{},
		func(string) { notified = true }, "task t1")
	if err != nil || r.Reason != placement.NoMatchingModel {
		t.Fatalf("r=%v err=%v, want NoMatchingModel", r.Reason, err)
	}
	if fake.calls != 1 || notified {
		t.Fatalf("permanent reason must not queue: calls=%d notified=%v", fake.calls, notified)
	}
}

func TestPickQueuedRespectsCancellation(t *testing.T) {
	fake := &queueFakeNodes{results: []placement.Result{{Reason: placement.NoFitMemory}}}
	e := queueEngine(fake)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := e.pickQueued(ctx, task.StepRequirements{}, nil, "task t1")
	if err == nil || !strings.Contains(err.Error(), "deadline") && err != context.Canceled {
		t.Fatalf("err=%v, want context cancellation", err)
	}
}
