package runner

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

type Runner interface {
	// Returns "local" for the free edition, or the node ID for remote workers.
	ID() string

	// Runs the agent loop and streams TaskResults.
	ExecuteTask(ctx context.Context, t *task.Spec, stream task.TaskStream) error

	StopTask(ctx context.Context, taskID string) error

	// Returns the latest dynamic telemetry for heartbeats/scheduling.
	Health(ctx context.Context) (*node.NodeHealth, error)
}

type ResultStream interface {
	Recv() (*task.Chunk, error)
}

type Submitter interface {
	SubmitTask(ctx context.Context, t *task.Spec) (ResultStream, error)
}

type NodeLister interface {
	Nodes(ctx context.Context) []*node.NodeSnapshot // core: just the local node
}
