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
	"github.com/mae-cli/mae-core/pkg/tools"
)

type ToolSnapshot struct {
	Infos []tools.ToolInfo
	Tools []tools.Tool
	Names []string
	Hash  string
}

type ToolSet struct {
	mu   sync.Mutex
	cfg  NodeConfig
	mgr  *MCPManager
	snap atomic.Pointer[ToolSnapshot]
}

func NewToolSet(id string, cfg NodeConfig) *ToolSet {
	return &ToolSet{cfg: cfg, mgr: NewMCPManager(id, config.Version)}
}

func (t *ToolSet) Snapshot() *ToolSnapshot {
	if s := t.snap.Load(); s != nil {
		return s
	}
	return &ToolSnapshot{}
}

func (t *ToolSet) Reload(ctx context.Context, servers []MCPServer) ReloadResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	res := t.mgr.Reload(ctx, FromNodeConfig(servers))
	mcpTools := t.mgr.Tools(ctx)
	names := DefaultTools(t.cfg, mcpTools...).Names()
	infos := make([]tools.ToolInfo, 0, len(mcpTools))
	for _, m := range mcpTools {
		infos = append(infos, tools.ToolInfo{
			Name:        m.Name(),
			Description: m.Description(),
			Destructive: m.Destructive(),
		})
	}
	t.snap.Store(&ToolSnapshot{Tools: mcpTools, Infos: infos, Names: names, Hash: hashOf(names, infos)})
	return res
}

func (t *ToolSet) Connected() map[string]bool { return t.mgr.Connected() }

func (t *ToolSet) Close() { t.mgr.Close() }

func DefaultTools(cfg NodeConfig, extra ...tools.Tool) *tools.Registry {
	r := tools.NewRegistry()

	r.Register(tools.GetTime())
	r.Register(tools.CreateDir(cfg.AllowedRoot))
	r.Register(tools.ListDir(cfg.AllowedRoot))
	r.Register(tools.ReadFile(cfg.AllowedRoot))
	r.Register(tools.WriteFile(cfg.AllowedRoot))
	r.Register(tools.GrepSearch(cfg.AllowedRoot))
	r.Register(tools.PodmanRunCode(cfg.AllowedRoot))
	r.Register(tools.PodmanRunFile(cfg.AllowedRoot))
	r.Register(tools.ShellExec(cfg.AllowedRoot))
	r.Register(tools.ReplaceInFile(cfg.AllowedRoot))
	r.Register(tools.GitStatus(cfg.AllowedRoot))
	r.Register(tools.GitDiff(cfg.AllowedRoot))
	r.Register(tools.GitLog(cfg.AllowedRoot))
	r.Register(tools.GitCommit(cfg.AllowedRoot))

	r.Register(tools.NewFindToolsTool()) // no registry arg (session-based version)

	// MCP tools, and anything else passed in by the caller.
	for _, t := range extra {
		r.Register(t)
	}

	return r
}

// Fingerprints the sorted tool names so the manager can detect changes.
func hashOf(names []string, infos []tools.ToolInfo) string {
	h := sha256.New()
	for _, n := range names {
		h.Write([]byte(n))
		h.Write([]byte{0})
	}
	sorted := slices.Clone(infos)
	slices.SortFunc(sorted, func(a, b tools.ToolInfo) int { return strings.Compare(a.Name, b.Name) })
	for _, i := range sorted {
		h.Write([]byte(i.Name))
		if i.Destructive {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
