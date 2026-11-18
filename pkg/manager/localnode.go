package manager

import (
	"sync"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/placement"
	"github.com/mae-cli/mae-core/pkg/task"
)

type NodeSet interface {
	SetSelf(info *node.NodeSnapshot)
	ListWorkers() []*node.NodeEntry
	PickWorkerForStep(req task.StepRequirements) task.PlacementResult
}

type localNode struct {
	mu       sync.RWMutex
	self     *node.NodeEntry // replaced, never mutated in place
	registry *task.TaskRegistry
}

func newLocalNode(registry *task.TaskRegistry) *localNode {
	return &localNode{registry: registry}
}

func (n *localNode) SetSelf(info *node.NodeSnapshot) {
	if info == nil {
		return
	}
	entry := &node.NodeEntry{
		ID:       node.ManagerNodeID,
		Snapshot: info,
	}
	c := entry.Clone() // defensive copy, caller may keep mutating info
	n.mu.Lock()
	n.self = c
	n.mu.Unlock()
}

func (n *localNode) ListWorkers() []*node.NodeEntry {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.self == nil {
		return nil
	}
	return []*node.NodeEntry{n.self.Clone()}
}

func (n *localNode) PickWorkerForStep(req task.StepRequirements) task.PlacementResult {
	n.mu.RLock()
	self := n.self
	n.mu.RUnlock()
	if self == nil {
		return task.PlacementResult{Reason: task.NoNodesOnline}
	}
	load := n.registry.CountByNode()
	return placement.Pick([]*node.NodeEntry{self}, req, load)
}

var _ NodeSet = (*localNode)(nil)
