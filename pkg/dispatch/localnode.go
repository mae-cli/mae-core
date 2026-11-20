package dispatch

import (
	"sync"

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
	mu       sync.RWMutex
	self     *node.Node // replaced, never mutated in place
	registry *task.TaskRegistry
}

func NewLocalNode(registry *task.TaskRegistry) *localNode {
	return &localNode{registry: registry}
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
	n.mu.RLock()
	self := n.self
	n.mu.RUnlock()
	if self == nil {
		return placement.Result{Reason: placement.NoNodesOnline}
	}
	load := n.registry.CountByNode()
	return placement.Pick([]*node.Node{self}, req, load)
}

var _ NodeSet = (*localNode)(nil)
