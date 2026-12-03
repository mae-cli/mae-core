package dispatch

import (
	"testing"
	"time"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
)

func testSnap() *node.Snapshot {
	return &node.Snapshot{
		OllamaReady:     true,
		AvailableModels: []*node.ModelInfo{{Name: "m:1b", VramMb: 100}},
	}
}

// Diagnostics must be probed on demand at placement time, at most once per
// refreshTTL — not polled in the background.
func TestPickRefreshesOnDemandWithinTTL(t *testing.T) {
	n := NewLocalNode(task.NewTaskRegistry())
	calls := 0
	n.SetRefresher(func() *node.Snapshot { calls++; return testSnap() })

	r := n.PickWorkerForStep(task.StepRequirements{})
	if r.Reason != placement.PlacementOK || r.ModelName != "m:1b" {
		t.Fatalf("first pick: reason=%v model=%q", r.Reason, r.ModelName)
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want 1", calls)
	}
	// second pick within the TTL shares the probe
	n.PickWorkerForStep(task.StepRequirements{})
	if calls != 1 {
		t.Fatalf("calls=%d after second pick within TTL, want 1", calls)
	}
	// stale entry -> probed again
	n.mu.Lock()
	n.lastRefresh = time.Now().Add(-2 * refreshTTL)
	n.mu.Unlock()
	n.PickWorkerForStep(task.StepRequirements{})
	if calls != 2 {
		t.Fatalf("calls=%d after TTL, want 2", calls)
	}
}

// Without a refresher, the initial SetSelf entry is used as-is.
func TestPickWithoutRefresherUsesStaticSelf(t *testing.T) {
	n := NewLocalNode(task.NewTaskRegistry())
	n.SetSelf(testSnap())
	if r := n.PickWorkerForStep(task.StepRequirements{}); r.Reason != placement.PlacementOK {
		t.Fatalf("reason=%v, want ok", r.Reason)
	}
}
