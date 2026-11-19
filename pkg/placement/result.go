package placement

import "github.com/mae-cli/mae-core/pkg/node"

// Outcome of matching a StepRequirements against the cluster.
type Result struct {
	Node      *node.NodeEntry
	ModelName string
	Reason    status
}
