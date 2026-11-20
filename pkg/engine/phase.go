package engine

import "github.com/mae-cli/mae-core/pkg/node"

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
