package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Anything results can be read from.
type RecvStream = recvStream

// Starts a task on a remote node and returns its result stream.
type RemoteOpener func(ctx context.Context, target *node.NodeEntry, t *task.Spec) (recvStream, error)

// The extension hooks. The zero value is plain mae-core:
// one local node, no remote dispatch, no listener.
type Options struct {
	Nodes      NodeSet                                     // nil = single local node
	RemoteOpen RemoteOpener                                // nil = no remote dispatch
	Serve      func(ctx context.Context, m *Manager) error // nil = no listener
}
