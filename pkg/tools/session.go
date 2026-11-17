package tools

import (
	"context"
	"path"
	"sync"
)

type sessionKey struct{}

type Session struct {
	reg      *Registry
	mu       sync.Mutex
	patterns []string // exact names or globs: "read_file", "fs__*", "*"
}

func (s *Session) Enable(names ...string) {
	s.mu.Lock()
	s.patterns = append(s.patterns, names...)
	s.mu.Unlock()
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

func (s *Session) Specs() []ToolSpec {
	var specs []ToolSpec
	for _, t := range s.reg.All() { // sorted, takes only the registry lock
		if s.Allows(t.Name()) {
			specs = append(specs, specOf(t))
		}
	}
	return specs
}

// Search enables and returns the top matches (capped so a vague query can't flood context).
func (s *Session) Search(query string, limit int) []Tool {
	m := s.reg.Match(query)
	if len(m) > limit {
		m = m[:limit]
	}
	for _, t := range m {
		s.Enable(t.Name())
	}
	return m
}

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

func SessionFrom(ctx context.Context) *Session {
	s, _ := ctx.Value(sessionKey{}).(*Session)
	return s
}

// Get returns the tool only if it exists in the pool AND this run may use it.
func (s *Session) Get(name string) (Tool, bool) {
	if !s.Allows(name) {
		return nil, false
	}
	return s.reg.Get(name)
}
