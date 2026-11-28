package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const connectTimeout = 60 * time.Second

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type MCPManager struct {
	mu       sync.Mutex
	reloadMu sync.Mutex

	client   *mcp.Client
	sessions []namedSession
}

// -----------------------------------------------------------------------------
// Constructor & Lifecycle
// -----------------------------------------------------------------------------

func NewMCPManager(clientName, clientVersion string) *MCPManager {
	client := mcp.NewClient(&mcp.Implementation{
		Name:    clientName,
		Version: clientVersion,
	}, nil)
	return &MCPManager{client: client}
}

func (m *MCPManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ns := range m.sessions {
		_ = ns.session.Close()
	}
	m.sessions = nil
}

// -----------------------------------------------------------------------------
// Server & Reload Management
// -----------------------------------------------------------------------------

func (m *MCPManager) AddServer(ctx context.Context, cfg config.MCPServerRuntime) error {
	if cfg.Name == "" || cfg.Command == "" {
		return errors.New("mcp server needs a name and command")
	}

	m.mu.Lock()
	for _, ns := range m.sessions {
		if ns.name == cfg.Name {
			m.mu.Unlock()
			return fmt.Errorf("mcp server %q already added", cfg.Name)
		}
	}
	m.mu.Unlock()

	session, err := m.connect(ctx, cfg)
	if err != nil {
		return fmt.Errorf("failed to connect to MCP server [%s]: %w", cfg.Name, err)
	}

	m.mu.Lock()
	m.sessions = append(m.sessions, namedSession{
		name: cfg.Name, cfg: cfg, session: session, overrides: cfg.Destructive,
	})
	m.mu.Unlock()
	return nil
}

// Makes the running set match `desired`. Use at boot and on every save.
// ctx must be long-lived (NOT an HTTP request context).
func (m *MCPManager) Reload(ctx context.Context, desired []config.MCPServerRuntime) ReloadResult {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	res := ReloadResult{
		Started: []string{}, Stopped: []string{}, Restarted: []string{}, Updated: []string{},
		Failed: map[string]string{},
	}

	want := make(map[string]struct{}, len(desired))
	for _, c := range desired {
		want[c.Name] = struct{}{}
	}

	m.mu.Lock()
	current := make(map[string]namedSession, len(m.sessions))
	for _, ns := range m.sessions {
		current[ns.name] = ns
	}
	m.mu.Unlock()

	for name := range current {
		if _, ok := want[name]; !ok {
			if s := m.drop(name); s != nil {
				_ = s.Close()
			}
			res.Stopped = append(res.Stopped, name)
		}
	}

	for _, cfg := range desired {
		old, exists := current[cfg.Name]

		switch {
		case !exists, needsRestart(old.cfg, cfg):
			// New first: a bad edit leaves the old one running.
			cctx, cancel := context.WithTimeout(ctx, connectTimeout)
			session, err := m.connect(cctx, cfg)
			cancel()
			if err != nil {
				res.Failed[cfg.Name] = err.Error()
				continue
			}
			prev := m.swap(namedSession{name: cfg.Name, cfg: cfg, session: session, overrides: cfg.Destructive})
			if prev != nil {
				_ = prev.Close()
				res.Restarted = append(res.Restarted, cfg.Name)
			} else {
				res.Started = append(res.Started, cfg.Name)
			}

		case !maps.Equal(old.cfg.Destructive, cfg.Destructive):
			m.setOverrides(cfg)
			res.Updated = append(res.Updated, cfg.Name)
		}
	}
	return res
}

// Reports which servers currently have a live session.
func (m *MCPManager) Connected() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]bool, len(m.sessions))
	for _, ns := range m.sessions {
		out[ns.name] = true
	}
	return out
}

// Lists every connected server's tools as tools.Tool values.
// Names are prefixed "<server>__<tool>" so servers can't collide.
func (m *MCPManager) Tools(ctx context.Context) []tools.Tool {
	m.mu.Lock()
	sessions := append([]namedSession(nil), m.sessions...)
	m.mu.Unlock()

	var out []tools.Tool
	for _, ns := range sessions {
		res, err := ns.session.ListTools(ctx, nil)
		if err != nil {
			log.Printf("mcp: list tools for %s: %v", ns.name, err)
			continue
		}
		for _, t := range res.Tools {
			schema, err := json.Marshal(t.InputSchema)
			if err != nil || len(schema) == 0 || string(schema) == "null" {
				schema = []byte(`{"type":"object","properties":{}}`)
			}
			out = append(out, &mcpTool{
				name:        ns.name + "__" + t.Name,
				rawName:     t.Name,
				desc:        t.Description,
				schema:      schema,
				destructive: isDestructive(t, ns.overrides),
				session:     ns.session,
			})
		}
	}
	return out
}

// -----------------------------------------------------------------------------
// Session & Connection Helpers
// -----------------------------------------------------------------------------

func (m *MCPManager) connect(ctx context.Context, cfg config.MCPServerRuntime) (*mcp.ClientSession, error) {
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Env = os.Environ()
	for k, v := range cfg.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return m.client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
}

// Installs ns under its name, returning the session it replaced (if any).
func (m *MCPManager) swap(ns namedSession) *mcp.ClientSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].name == ns.name {
			old := m.sessions[i].session
			m.sessions[i] = ns
			return old
		}
	}
	m.sessions = append(m.sessions, ns)
	return nil
}

func (m *MCPManager) drop(name string) *mcp.ClientSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].name == name {
			old := m.sessions[i].session
			m.sessions = append(m.sessions[:i], m.sessions[i+1:]...)
			return old
		}
	}
	return nil
}

func (m *MCPManager) setOverrides(cfg config.MCPServerRuntime) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sessions {
		if m.sessions[i].name == cfg.Name {
			m.sessions[i].cfg = cfg
			m.sessions[i].overrides = cfg.Destructive
			return
		}
	}
}

// -----------------------------------------------------------------------------
// Policy & Diff Helpers
// -----------------------------------------------------------------------------

// slices.Equal / maps.Equal treat nil and empty as equal (omitempty round-trips).
func needsRestart(a, b config.MCPServerRuntime) bool {
	return a.Command != b.Command ||
		!slices.Equal(a.Args, b.Args) ||
		!maps.Equal(a.Env, b.Env)
}

// Fail closed: unknown tools require approval.
func isDestructive(t *mcp.Tool, overrides map[string]bool) bool {
	if v, ok := overrides[t.Name]; ok {
		return v
	}
	if t.Annotations != nil && t.Annotations.ReadOnlyHint {
		return false
	}
	return true
}
