package tools

import (
	"sort"
	"strings"
	"sync"
)

type Registry struct {
	mu       sync.RWMutex
	allTools map[string]Tool
}

func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{allTools: make(map[string]Tool)}
	for _, t := range ts {
		r.Register(t)
	}
	return r
}

// -----------------------------------------------------------------------------
// Create
// -----------------------------------------------------------------------------

func (r *Registry) Register(t Tool) {
	if t == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.allTools[t.Name()] = t
}

// -----------------------------------------------------------------------------
// Read
// -----------------------------------------------------------------------------

func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.allTools[name]
	return t, ok
}

// Returns tools sorted by name, so prompts are deterministic.
func (r *Registry) All() []Tool {
	r.mu.RLock()
	out := make([]Tool, 0, len(r.allTools))
	for _, t := range r.allTools {
		out = append(out, t)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (r *Registry) Names() []string {
	all := r.All()
	names := make([]string, len(all))
	for i, t := range all {
		names[i] = t.Name()
	}
	return names
}

// Ranks tools against a free-text query. Only MCP tools (server__name)
// are searchable: built-ins are granted per role, and find_tools must not be
// a way around that (e.g. a chat run unlocking shell_exec).
// When server is non-empty, only that server's tools (server__*) are ranked,
// so one server's tools can't crowd out another's.
func (r *Registry) Match(query, server string) []Tool {
	prefix := ""
	if s := strings.TrimSpace(server); s != "" {
		prefix = s + mcpSep
	}
	var pool []Tool
	for _, t := range r.All() {
		if t.Name() == NameFindTools || !isMCP(t.Name()) {
			continue
		}
		if prefix != "" && !strings.HasPrefix(t.Name(), prefix) {
			continue
		}
		pool = append(pool, t)
	}
	if out := rank(query, pool); len(out) > 0 {
		return out
	}
	// Fallback: plain substring match, so exact names still work.
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []Tool
	for _, t := range pool {
		if strings.Contains(strings.ToLower(t.Name()), q) {
			out = append(out, t)
		}
	}
	// Same tie rules as the scorer: read-only first, then read-verb tools,
	// since the substring fallback is otherwise alphabetical.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Destructive() != out[j].Destructive() {
			return !out[i].Destructive()
		}
		_, ni, _ := strings.Cut(out[i].Name(), mcpSep)
		_, nj, _ := strings.Cut(out[j].Name(), mcpSep)
		return isReadTool(set(tokens(ni), nil)) && !isReadTool(set(tokens(nj), nil))
	})
	return out
}

// -----------------------------------------------------------------------------
// Delete
// -----------------------------------------------------------------------------

// Drops every tool with the prefix, e.g. "fs__" on MCP reconnect.
func (r *Registry) Unregister(prefix string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range r.allTools {
		if strings.HasPrefix(name, prefix) {
			delete(r.allTools, name)
		}
	}
}
