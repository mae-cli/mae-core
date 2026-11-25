package dispatch

import (
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
)

type NodeSet interface {
	SetSelf(info *node.Snapshot)
	ListWorkers() []*node.Node
	PickWorkerForStep(req task.StepRequirements) placement.Result
}

type localNode struct {
	mu          sync.RWMutex
	self        *node.Node // replaced, never mutated in place
	registry    *task.TaskRegistry
	refresh     func() *node.Snapshot // on-demand telemetry probe; nil = never
	lastRefresh time.Time
}

// refreshTTL bounds how often the on-demand probe runs, so a burst of
// placements (parallel plan steps) shares one query instead of N.
const refreshTTL = 2 * time.Second

func NewLocalNode(registry *task.TaskRegistry) *localNode {
	return &localNode{registry: registry}
}

// SetRefresher installs the on-demand telemetry probe used at placement time.
func (n *localNode) SetRefresher(f func() *node.Snapshot) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.refresh = f
}

func (n *localNode) SetSelf(info *node.Snapshot) {
	if info == nil {
		return
	}
	entry := &node.Node{
		ID:       node.ManagerNodeID,
		Snapshot: info,
	}
	c := entry.Clone() // defensive copy, caller may keep mutating info
	n.mu.Lock()
	n.self = c
	n.mu.Unlock()
}

func (n *localNode) ListWorkers() []*node.Node {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.self == nil {
		return nil
	}
	return []*node.Node{n.self.Clone()}
}

func (n *localNode) PickWorkerForStep(req task.StepRequirements) placement.Result {
	n.mu.Lock()
	defer n.mu.Unlock()
	// System diagnostics are queried on demand at model-selection time (at
	// most once per refreshTTL), not polled periodically.
	if n.refresh != nil && (n.self == nil || time.Since(n.lastRefresh) > refreshTTL) {
		if snap := n.refresh(); snap != nil {
			n.self = (&node.Node{ID: node.ManagerNodeID, Snapshot: snap}).Clone()
			n.lastRefresh = time.Now()
		}
	}
	if n.self == nil {
		return placement.Result{Reason: placement.NoNodesOnline}
	}
	load := n.registry.CountByNode()
	return placement.Pick([]*node.Node{n.self}, req, load)
}

var _ NodeSet = (*localNode)(nil)
