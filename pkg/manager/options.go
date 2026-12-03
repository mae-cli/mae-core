package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/dispatch"
)

// The extension hooks. The zero value is plain mae-core:
// one local node, no remote dispatch, no listener.
type Options struct {
	Nodes      dispatch.NodeSet                            // nil = single local node
	RemoteOpen dispatch.RemoteOpener                       // nil = no remote dispatch
	Serve      func(ctx context.Context, m *Manager) error // nil = no listener
}
