package manager

import (
	"context"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/dispatch"
	"github.com/mae-cli/mae-core/pkg/mcp"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// What the CLI, TUI and HTTP API depend on for mae-core task execution
type ManagerService interface {
	SubmitTask(ctx context.Context, t *task.Spec) (dispatch.RecvStream, error)
	ListWorkers() []*node.Node

	// MCP
	MCPServers() []config.MCPServerSpec
	MCPConnected() map[string]bool
	ReloadMCP(ctx context.Context, servers []config.MCPServerSpec) (mcp.ReloadResult, error)
}
