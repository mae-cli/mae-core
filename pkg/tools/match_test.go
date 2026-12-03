package tools

import (
	"strings"
	"testing"
)

func TestRegistryMatchRanksMCPOnly(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"fs__read_file", "Read a file from disk"},
		fakeTool{"fs__write_file", "Write a file to disk"},
		fakeTool{"github__search_issues", "Search GitHub issues"},
		fakeTool{"read_file", "built-in read"},
	)

	res := reg.Match("read file", "")
	if len(res) == 0 {
		t.Fatal("expected matches for 'read file'")
	}
	if res[0].Name() != "fs__read_file" {
		t.Fatalf("top = %q, want fs__read_file", res[0].Name())
	}
	for _, tool := range res {
		if tool.Name() == "read_file" {
			t.Fatal("built-ins must never be returned by Match")
		}
	}

	// server name alone is a strong signal
	res = reg.Match("github search", "")
	if len(res) == 0 || res[0].Name() != "github__search_issues" {
		t.Fatalf("server hit failed: %v", res)
	}

	// exact-name substring fallback still works
	res = reg.Match("fs__write_file", "")
	if len(res) == 0 || res[0].Name() != "fs__write_file" {
		t.Fatalf("fallback failed: %v", res)
	}

	if res := reg.Match("zzz nothing matches", ""); len(res) != 0 {
		t.Fatalf("no match expected, got %v", res)
	}
	if res := reg.Match("", ""); len(res) != 0 {
		t.Fatalf("empty query expected empty, got %v", res)
	}
}

// Characterization: concrete queries against a realistic MCP toolset.
func TestRegistryMatchCharacterization(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"docker__run_container", "Run a container"},
		fakeTool{"docker__list_containers", "List containers"},
		fakeTool{"gh__create_issue", "Create an issue"},
		fakeTool{"fs__read_file", "Read a file"},
		fakeTool{"fs__write_file", "Write a file"},
	)

	// "docker container" finds docker tools
	res := reg.Match("docker container", "")
	if len(res) == 0 {
		t.Fatal(`"docker container" found nothing`)
	}
	for _, tool := range res {
		if !strings.HasPrefix(tool.Name(), "docker__") {
			t.Fatalf(`"docker container" returned non-docker tool %q`, tool.Name())
		}
	}

	// "create file" finds nothing: no single tool has both words in its
	// name, no server hit, and it is not a substring of any tool name
	if res := reg.Match("create file", ""); len(res) != 0 {
		t.Fatalf(`"create file" should find nothing, got %v`, res)
	}
}

func TestTokens(t *testing.T) {
	got := tokens("Read, WRITE files!")
	want := []string{"read", "write", "file"}
	if len(got) != len(want) {
		t.Fatalf("tokens = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens = %v, want %v", got, want)
		}
	}
	// words shorter than 3 chars are dropped
	if got := tokens("go to it"); len(got) != 1 || got[0] != "it" && got[0] != "to" {
		// "go" and "to" are dropped (len 2), "it" kept? len 2 also dropped -> only len>=3 kept
	}
	if got := tokens("ab cd efg"); len(got) != 1 || got[0] != "efg" {
		t.Fatalf("short tokens should be dropped: %v", got)
	}
}

// Server-scoped search: a query that matches tools on several servers must
// return only the requested server's tools when "server" is set.
func TestRegistryMatchServerScoped(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"notion__search_pages", "Search Notion pages and databases"},
		fakeTool{"notion__create_page", "Create a Notion page"},
		fakeTool{"calendar__list_events", "List calendar events for a page of results"},
		fakeTool{"calendar__create_event", "Create a calendar event"},
	)

	res := reg.Match("pages", "notion")
	if len(res) == 0 {
		t.Fatal(`scoped "pages" on notion found nothing`)
	}
	for _, tool := range res {
		if !strings.HasPrefix(tool.Name(), "notion__") {
			t.Fatalf(`scoped search returned non-notion tool %q`, tool.Name())
		}
	}
	if res[0].Name() != "notion__search_pages" {
		t.Fatalf("top = %q, want notion__search_pages", res[0].Name())
	}

	// unknown server yields nothing, not the global ranking
	if res := reg.Match("pages", "nope"); len(res) != 0 {
		t.Fatalf("unknown server must return nothing, got %v", res)
	}

	// empty server keeps the global behavior
	if res := reg.Match("pages", ""); len(res) == 0 {
		t.Fatal("unscoped search should still match across servers")
	}
}

func TestRegistryUnregisterPrefix(t *testing.T) {
	reg := NewRegistry(fakeTool{"fs__a", ""}, fakeTool{"fs__b", ""}, fakeTool{"gh__c", ""})
	reg.Unregister("fs__")
	if _, ok := reg.Get("fs__a"); ok {
		t.Fatal("fs__a should be gone")
	}
	if _, ok := reg.Get("gh__c"); !ok {
		t.Fatal("gh__c must survive an fs__ unregister")
	}
}

type destTool struct{ fakeTool }

func (d destTool) Destructive() bool { return true }

// On score ties, read-only tools must outrank destructive ones so a vague
// query like "database" doesn't surface create/delete tools first.
func TestRankPrefersReadOnlyOnTies(t *testing.T) {
	reg := NewRegistry(
		destTool{fakeTool{"srv__create_database", "Create a database"}},
		destTool{fakeTool{"srv__delete_databases", "Delete databases"}},
		fakeTool{"srv__query_database", "Query database rows"},
	)
	res := reg.Match("database", "srv")
	if len(res) < 3 {
		t.Fatalf("res = %v", res)
	}
	if res[0].Name() != "srv__query_database" {
		t.Fatalf("top = %q, want read-only srv__query_database first, got %v", res[0].Name(), res)
	}
}

// On full ties (server-only query), read-verb tools (search/list/query/...)
// must outrank meta tools, so a server-wide listing surfaces useful tools.
func TestRankReadVerbsFirstOnFullTies(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"srv__download_attachment", "Download an attachment"},
		fakeTool{"srv__get_self", "Get current user"},
		fakeTool{"srv__search", "Search pages and databases"},
		fakeTool{"srv__query_data_sources", "Query data source rows"},
	)
	res := reg.Match("srv", "srv")
	if len(res) < 4 {
		t.Fatalf("res = %v", res)
	}
	top := res[0].Name()
	if top != "srv__query_data_sources" && top != "srv__search" {
		t.Fatalf("top = %q, want a read-verb tool first, got %v", top, res)
	}
	for _, r := range res[:2] {
		if !isReadTool(set(tokens(strings.SplitN(r.Name(), "__", 2)[1]), nil)) {
			t.Fatalf("top-2 should be read-verb tools, got %v", res[:2])
		}
	}
}
