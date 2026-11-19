package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/mae-cli/mae-core/pkg/config"
	localmcp "github.com/mae-cli/mae-core/pkg/mcp"
	"github.com/mae-cli/mae-core/pkg/tools"
)

// An immutable point-in-time view of available tools and their fingerprint.
type ToolSnapshot struct {
	Infos []tools.ToolInfo
	Tools []tools.Tool
	Names []string
	Hash  string
}

// Manages built-in and MCP-backed tools with safe concurrent snapshot reads.
type ToolSet struct {
	mu   sync.Mutex
	cfg  NodeConfig
	mgr  *localmcp.MCPManager
	snap atomic.Pointer[ToolSnapshot]
}

// Sreates a ToolSet backed by an MCPManager for the given node ID.
func NewToolSet(id string, cfg NodeConfig) *ToolSet {
	return &ToolSet{
		cfg: cfg,
		mgr: localmcp.NewMCPManager(id, config.Version),
	}
}

// Returns the latest tool snapshot, or an empty snapshot before the first Reload.
func (t *ToolSet) Snapshot() *ToolSnapshot {
	if s := t.snap.Load(); s != nil {
		return s
	}
	return &ToolSnapshot{}
}

// Reconciles MCP servers with the current config and atomically publishes a new snapshot.
func (t *ToolSet) Reload(ctx context.Context, servers []config.MCPServerSpec) localmcp.ReloadResult {
	// Serialize reloads so concurrent config updates do not race on MCPManager state.
	t.mu.Lock()
	defer t.mu.Unlock()

	res := t.mgr.Reload(ctx, localmcp.FromConfig(servers))
	mcpTools := t.mgr.Tools(ctx)

	names := DefaultTools(t.cfg, mcpTools...).Names()
	slices.Sort(names)

	infos := make([]tools.ToolInfo, 0, len(mcpTools))
	for _, m := range mcpTools {
		infos = append(infos, tools.ToolInfo{
			Name:        m.Name(),
			Description: m.Description(),
			Destructive: m.Destructive(),
		})
	}

	t.snap.Store(&ToolSnapshot{
		Tools: mcpTools,
		Infos: infos,
		Names: names,
		Hash:  hashOf(names, infos),
	})
	return res
}

// Returns connection status keyed by MCP server name.
func (t *ToolSet) Connected() map[string]bool {
	return t.mgr.Connected()
}

// Shuts down the underlying MCP manager.
func (t *ToolSet) Close() {
	t.mgr.Close()
}

// Builds a registry containing built-in node tools plus any extra (e.g. MCP) tools.
func DefaultTools(cfg NodeConfig, extra ...tools.Tool) *tools.Registry {
	r := tools.NewRegistry()

	// Time & filesystem tools.
	r.Register(tools.GetTime())
	r.Register(tools.CreateDir(cfg.AllowedRoot))
	r.Register(tools.ListDir(cfg.AllowedRoot))
	r.Register(tools.ReadFile(cfg.AllowedRoot))
	r.Register(tools.WriteFile(cfg.AllowedRoot))
	r.Register(tools.GrepSearch(cfg.AllowedRoot))
	r.Register(tools.ReplaceInFile(cfg.AllowedRoot))

	// Execution & container tools.
	r.Register(tools.PodmanRunCode(cfg.AllowedRoot))
	r.Register(tools.PodmanRunFile(cfg.AllowedRoot))
	r.Register(tools.ShellExec(cfg.AllowedRoot))

	// Git tools.
	r.Register(tools.GitStatus(cfg.AllowedRoot))
	r.Register(tools.GitDiff(cfg.AllowedRoot))
	r.Register(tools.GitLog(cfg.AllowedRoot))
	r.Register(tools.GitCommit(cfg.AllowedRoot))

	// Dynamic tool discovery (session-based, no registry argument required).
	r.Register(tools.NewFindToolsTool())

	// External / MCP tools.
	for _, t := range extra {
		r.Register(t)
	}

	return r
}

// Computes a deterministic short fingerprint of tool names and MCP tool metadata
// so callers can detect toolset changes.
func hashOf(names []string, infos []tools.ToolInfo) string {
	h := sha256.New()

	sortedNames := slices.Clone(names)
	slices.Sort(sortedNames)
	for _, n := range sortedNames {
		h.Write([]byte(n))
		h.Write([]byte{0})
	}

	sortedInfos := slices.Clone(infos)
	slices.SortFunc(sortedInfos, func(a, b tools.ToolInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, info := range sortedInfos {
		h.Write([]byte(info.Name))
		if info.Destructive {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
	}

	return hex.EncodeToString(h.Sum(nil))[:16]
}
