package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/mcp"
	"github.com/mae-cli/mae-core/pkg/node"
)

// -----------------------------------------------------------------------------
// Exported Queries
// -----------------------------------------------------------------------------

func (m *Manager) MCPServers() []config.MCPServerSpec {
	m.mcpMu.Lock()
	defer m.mcpMu.Unlock()
	return append([]config.MCPServerSpec(nil), m.mcpServers...)
}

func (m *Manager) MCPConnected() map[string]bool {
	select {
	case <-m.ready:
		return m.tools.Connected()
	default:
		return map[string]bool{}
	}
}

// -----------------------------------------------------------------------------
// Exported Mutations / Reload
// -----------------------------------------------------------------------------

func (m *Manager) ReloadMCP(ctx context.Context, servers []config.MCPServerSpec) (mcp.ReloadResult, error) {
	select {
	case <-m.ready:
	default:
		return mcp.ReloadResult{}, ErrNotReady
	}

	if err := mcp.ValidateMCPServers(servers); err != nil {
		return mcp.ReloadResult{}, fmt.Errorf("%w: %v", ErrInvalidMCP, err)
	}
	dir, err := config.GetMaeDir()
	if err != nil {
		return mcp.ReloadResult{}, err
	}
	cfg, err := node.SaveMCPServers(dir, servers)
	if err != nil {
		return mcp.ReloadResult{}, err
	}

	m.mcpMu.Lock()
	m.mcpServers = cfg.MCPServers
	m.mcpMu.Unlock()

	res := m.tools.Reload(ctx, cfg.MCPServers)
	manifest := m.staticManifest(ctx)
	m.cachedModels = manifest.AvailableModels
	m.lastModelsHash = manifest.ModelsHash
	m.nodes.SetSelf(manifest)
	return res, nil
}

// -----------------------------------------------------------------------------
// Internal Reload & Helpers
// -----------------------------------------------------------------------------

// Applies on-disk config. Bad config keeps the old set running.
func (m *Manager) reloadMCPFromFile(ctx context.Context) {
	m.mcpReloadMu.Lock()
	defer m.mcpReloadMu.Unlock()

	dir, err := config.GetMaeDir()
	if err != nil {
		log.Printf("mcp: reload: %v", err)
		return
	}
	cfg, err := node.LoadNodeConfig(dir)
	if err != nil {
		log.Printf("mcp: reload skipped, can't read config: %v", err)
		return
	}
	if err := mcp.ValidateMCPServers(cfg.MCPServers); err != nil {
		log.Printf("mcp: reload skipped, invalid config: %v", err)
		return
	}
	cur, _ := json.Marshal(m.MCPServers())
	next, _ := json.Marshal(cfg.MCPServers)
	if bytes.Equal(cur, next) {
		return
	}

	m.mcpMu.Lock()
	m.mcpServers = cfg.MCPServers
	m.mcpMu.Unlock()

	res := m.tools.Reload(ctx, cfg.MCPServers)
	log.Printf("mcp: reloaded started=%v stopped=%v restarted=%v updated=%v failed=%v",
		res.Started, res.Stopped, res.Restarted, res.Updated, res.Failed)
}

// Returns the distinct MCP server prefixes, sorted.
func mcpServers(names []string) []string {
	seen := map[string]bool{}
	for _, n := range names {
		if server, _, ok := strings.Cut(n, "__"); ok {
			seen[server] = true
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
