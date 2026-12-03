package tools

import (
	"context"
	"encoding/json"
	"testing"
)

type fakeTool struct {
	name string
	desc string
}

func (f fakeTool) Name() string            { return f.name }
func (f fakeTool) Description() string     { return f.desc }
func (f fakeTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (f fakeTool) Destructive() bool       { return false }
func (f fakeTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return "ok", nil
}

func newTestRegistry() *Registry {
	return NewRegistry(
		fakeTool{"read_file", "Read a file"},
		fakeTool{"write_file", "Write a file"},
		fakeTool{"fs__read_file", "Read a file from the fs server"},
		fakeTool{"fs__write_file", "Write a file to the fs server"},
		fakeTool{"github__search_issues", "Search GitHub issues"},
	)
}

func TestSessionAllowsGlobs(t *testing.T) {
	s := newTestRegistry().NewSession("read_file", "fs__*")
	if !s.Allows("read_file") || !s.Allows("fs__read_file") || !s.Allows("fs__anything") {
		t.Fatal("expected read_file and fs__* to be allowed")
	}
	if s.Allows("write_file") || s.Allows("github__search_issues") {
		t.Fatal("write_file / github__search_issues must stay locked")
	}

	all := newTestRegistry().NewSession("*")
	if !all.Allows("github__search_issues") || !all.Allows("write_file") {
		t.Fatal("'*' should allow everything")
	}
}

func TestSessionGetRequiresAllowance(t *testing.T) {
	s := newTestRegistry().NewSession("read_file")
	if _, ok := s.Get("read_file"); !ok {
		t.Fatal("allowed tool should be returned")
	}
	if _, ok := s.Get("write_file"); ok {
		t.Fatal("tool exists in registry but is not allowed: must not be returned")
	}
	if _, ok := s.Get("nonexistent"); ok {
		t.Fatal("unknown tool must not be returned")
	}
}

func TestSessionSpecsOnlyAllowed(t *testing.T) {
	s := newTestRegistry().NewSession("read_file", "fs__read_file")
	specs := s.Specs()
	names := map[string]bool{}
	for _, sp := range specs {
		names[sp.Function.Name] = true
		if sp.Function.Parameters == nil {
			t.Fatal("spec parameters must never be nil")
		}
	}
	if len(names) != 2 || !names["read_file"] || !names["fs__read_file"] {
		t.Fatalf("specs = %v", names)
	}
}

func TestSessionEnableDedupes(t *testing.T) {
	s := newTestRegistry().NewSession("read_file")
	s.Enable("read_file", "write_file", "")
	if !s.Allows("write_file") || s.Allows("gh__search") {
		t.Fatal("Enable should add exactly write_file")
	}
	s.Enable("write_file")
	got, _ := s.Get("write_file")
	if got == nil {
		t.Fatal("Get after double Enable should still work")
	}
}

func TestSessionSearchUnlocksMCPOnly(t *testing.T) {
	reg := newTestRegistry()
	s := reg.NewSession("read_file")

	// built-ins are not searchable: searching "read file" must not unlock more built-ins
	res, _ := s.Search("read file", "", 5)
	for _, tool := range res {
		if tool.Name() == "write_file" {
			t.Fatal("search must not unlock built-in write_file")
		}
	}

	res, _ = s.Search("read file", "", 5)
	if len(res) == 0 {
		t.Fatal("expected fs__read_file to match")
	}
	if res[0].Name() != "fs__read_file" {
		t.Fatalf("top match = %q", res[0].Name())
	}
	if !s.Allows("fs__read_file") {
		t.Fatal("Search should enable the matched tools")
	}

	if got, _ := s.Search("anything", "", 0); got != nil {
		t.Fatalf("limit 0 must return nil, got %v", got)
	}
	if got, _ := s.Search("", "", 5); got != nil {
		t.Fatalf("empty query must return nil, got %v", got)
	}
}

func TestSessionSearchServerScoped(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"notion__search_pages", "Search Notion pages"},
		fakeTool{"calendar__list_events", "List calendar events"},
	)
	s := reg.NewSession("read_file")

	res, _ := s.Search("pages", "notion", 8)
	if len(res) != 1 || res[0].Name() != "notion__search_pages" {
		t.Fatalf("scoped search = %v, want only notion__search_pages", res)
	}
	if !s.Allows("notion__search_pages") {
		t.Fatal("scoped Search should enable the matched tool")
	}
	if s.Allows("calendar__list_events") {
		t.Fatal("scoped Search must not enable other servers' tools")
	}
}

func TestSessionSearchCapsResults(t *testing.T) {
	reg := newTestRegistry()
	s := reg.NewSession()
	res, _ := s.Search("fs", "", 1)
	if len(res) != 1 {
		t.Fatalf("limit 1 = %d results", len(res))
	}
}

func TestSessionContextRoundTrip(t *testing.T) {
	s := newTestRegistry().NewSession("read_file")
	ctx := WithSession(context.Background(), s)
	if SessionFrom(ctx) != s {
		t.Fatal("session not stored in context")
	}
	if SessionFrom(context.Background()) != nil {
		t.Fatal("empty context should give nil session")
	}
}
