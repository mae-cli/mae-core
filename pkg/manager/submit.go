package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/dispatch"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Runs a task in-process and streams results back.
// It's the same path as the gRPC SubmitTask, without the network.
func (m *Manager) SubmitTask(ctx context.Context, t *task.Spec) (dispatch.RecvStream, error) {
	if m.srv == nil {
		return nil, task.ErrNotStarted
	}

	pipe := dispatch.NewLocalPipe(ctx)
	go func() {
		defer close(pipe.Ch)
		pipe.Err = m.srv.Run(ctx, t, pipe)
	}()

	return pipe, nil
}

func (m *Manager) ListWorkers() []*node.Node {
	return m.nodes.ListWorkers()
}
