package dispatch

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

type RecvStream interface {
	Recv() (*task.Chunk, error)
}

type RemoteOpener func(ctx context.Context, target *node.Node, t *task.Spec) (RecvStream, error)
