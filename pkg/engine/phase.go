package engine

import (
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Describes one worker call as a phase.
type phaseSpec struct {
	Input string
	Name  string     // classify | plan#1 | step:<id>#<attempt> | chat
	Node  *node.Node // nil if placement failed
	Model string
}

func (p phaseSpec) NodeID() string {
	if p.Node == nil {
		return ""
	}
	return p.Node.ID
}

// Records a phase that never got a stream (placement/connect/submit).
func (e *Engine) failPhase(parentID string, ph phaseSpec, err error) {
	id := e.registry.BeginStep(parentID, task.Step{
		Type: task.StepPhase, Name: ph.Name, Input: ph.Input,
		NodeID: ph.NodeID(), Model: ph.Model,
		Status: task.StatusFailed, Error: err.Error(),
	})
	e.registry.EndStep(parentID, id, nil)
}

// Records an instant phase with a fixed status (e.g. skipped).
func (e *Engine) markPhase(parentID string, ph phaseSpec, status string) {
	id := e.registry.BeginStep(parentID, task.Step{
		Type: task.StepPhase, Name: ph.Name, Status: status,
	})
	e.registry.EndStep(parentID, id, nil)
}
