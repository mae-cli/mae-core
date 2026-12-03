package tools

import (
	"context"
	"encoding/json"
	"path"
	"sync"
)

type sessionKey struct{}

type Session struct {
	mu       sync.Mutex
	reg      *Registry
	patterns []string // exact names or globs: "read_file", "fs__*", "*"
}

func (r *Registry) NewSession(allowed ...string) *Session {
	return &Session{reg: r, patterns: append([]string(nil), allowed...)}
}

// ─────────────────────────────────────────────────────────────────────────────
// Context helpers
// ─────────────────────────────────────────────────────────────────────────────

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

func SessionFrom(ctx context.Context) *Session {
	s, _ := ctx.Value(sessionKey{}).(*Session)
	return s
}

// ─────────────────────────────────────────────────────────────────────────────
// Session methods
// ─────────────────────────────────────────────────────────────────────────────

func (s *Session) Enable(names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	seen := make(map[string]struct{}, len(s.patterns))
	for _, p := range s.patterns {
		seen[p] = struct{}{}
	}
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; !ok {
			s.patterns = append(s.patterns, name)
			seen[name] = struct{}{}
		}
	}
}

// enables and returns the top matches (capped so a vague query can't flood
// context) plus the total number of matches before capping. server optionally
// restricts the search to one MCP server.
func (s *Session) Search(query, server string, limit int) ([]Tool, int) {
	m := s.reg.Match(query, server)
	total := len(m)
	if limit > 0 && len(m) > limit {
		m = m[:limit]
	} else if limit == 0 {
		return nil, total
	}
	for _, t := range m {
		// Dynamically unlock the relevant MCP tools on demand
		s.Enable(t.Name())
	}
	return m, total
}

func (s *Session) Allows(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

// returns the tool only if it exists in the pool AND this run may use it.
func (s *Session) Get(name string) (Tool, bool) {
	if !s.Allows(name) {
		return nil, false
	}
	return s.reg.Get(name)
}

func (s *Session) Specs() []ToolSpec {
	var specs []ToolSpec
	for _, t := range s.reg.All() { // sorted, takes only the registry lock
		if s.Allows(t.Name()) {
			specs = append(specs, specOf(t))
		}
	}
	return specs
}

// ─────────────────────────────────────────────────────────────────────────────
// Internal helpers
// ─────────────────────────────────────────────────────────────────────────────

func specOf(t Tool) ToolSpec {
	schema := t.Schema()
	if len(schema) == 0 || string(schema) == "null" {
		schema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return ToolSpec{Type: "function", Function: FunctionSpec{
		Name: t.Name(), Description: t.Description(), Parameters: schema,
	}}
}
