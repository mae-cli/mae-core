package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// What callers read task results from.
type ResultStream interface {
	Recv() (*task.Chunk, error)
}

// Runs a task in-process and streams results back.
// It's the same path as the gRPC SubmitTask, without the network.
func (m *Manager) SubmitTask(ctx context.Context, t *task.Spec) (ResultStream, error) {
	if m.srv == nil {
		return nil, task.ErrNotStarted
	}

	pipe := newLocalPipe(ctx)
	go func() {
		defer close(pipe.ch)
		pipe.err = m.srv.run(ctx, t, pipe)
	}()

	return pipe, nil
}

func (m *Manager) ListWorkers() []*node.NodeEntry {
	return m.nodes.ListWorkers()
}
