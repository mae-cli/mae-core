package tools

import (
	"encoding/json"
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

func (r *Registry) NewSession(allowed ...string) *Session {
	return &Session{reg: r, patterns: append([]string(nil), allowed...)}
}

func (r *Registry) Register(t Tool) {
	if t == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.allTools[t.Name()] = t
}

func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.allTools[name]
	return t, ok
}

func specOf(t Tool) ToolSpec {
	schema := t.Schema()
	if len(schema) == 0 || string(schema) == "null" {
		schema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return ToolSpec{Type: "function", Function: FunctionSpec{
		Name: t.Name(), Description: t.Description(), Parameters: schema,
	}}
}

// All returns tools sorted by name, so prompts are deterministic.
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

// Match is read-only: no activation.
func (r *Registry) Match(query string) []Tool {
	q := strings.ToLower(query)
	var out []Tool
	for _, t := range r.All() {
		if t.Name() == NameFindTools {
			continue
		}
		if strings.Contains(strings.ToLower(t.Name()), q) ||
			strings.Contains(strings.ToLower(t.Description()), q) {
			out = append(out, t)
		}
	}
	return out
}

// Unregister drops every tool with the prefix, e.g. "fs__" on MCP reconnect.
func (r *Registry) Unregister(prefix string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range r.allTools {
		if strings.HasPrefix(name, prefix) {
			delete(r.allTools, name)
		}
	}
}
