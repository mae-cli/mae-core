package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type schemaTool struct {
	fakeTool
	schema string
}

func (s schemaTool) Schema() json.RawMessage { return json.RawMessage(s.schema) }

func TestFindToolsResultIncludesSchemaAndEnables(t *testing.T) {
	reg := NewRegistry(
		schemaTool{fakeTool{"notion__query_sql", "Query a Notion data source with SQL"}, `{"type":"object","properties":{"sql":{"type":"string"}},"required":["sql"]}`},
		fakeTool{"calendar__list_events", "List calendar events"},
	)
	sess := reg.NewSession("read_file")
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"query sql","server":"notion"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "notion__query_sql") {
		t.Fatalf("result missing tool name:\n%s", out)
	}
	if !strings.Contains(out, `"sql"`) {
		t.Fatalf("result must include the input schema so the model can build the call:\n%s", out)
	}
	if strings.Contains(out, "calendar__list_events") {
		t.Fatalf("server-scoped result leaked another server's tool:\n%s", out)
	}
	if !sess.Allows("notion__query_sql") {
		t.Fatal("matched tool should be enabled after find_tools")
	}
}

// A query that names a server scopes the search to it automatically, even
// without the server argument — generic, works for any configured server.
func TestFindToolsAutoScopesToNamedServer(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"notion__query_sql", "Query a Notion data source with SQL"},
		fakeTool{"calendar__list_events", "List calendar events"},
	)
	sess := reg.NewSession()
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"notion database query"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, `Scoped to server "notion"`) {
		t.Fatalf("expected auto-scope notice:\n%s", out)
	}
	if strings.Contains(out, "calendar__list_events") {
		t.Fatalf("auto-scoped result leaked another server's tool:\n%s", out)
	}
	if !sess.Allows("notion__query_sql") {
		t.Fatal("matched tool should be enabled")
	}
}

func TestServerFromQuery(t *testing.T) {
	names := []string{"notion__a", "calendar__b", "read_file"}
	if got := serverFromQuery("show my notion todo", names); got != "notion" {
		t.Fatalf("got %q, want notion", got)
	}
	if got := serverFromQuery("Calendar events please", names); got != "calendar" {
		t.Fatalf("case-insensitive: got %q, want calendar", got)
	}
	if got := serverFromQuery("list files", names); got != "" {
		t.Fatalf("no server named: got %q, want empty", got)
	}
}

func TestFindToolsNoMatchMentionsServer(t *testing.T) {
	reg := NewRegistry(fakeTool{"notion__query_sql", "Query with SQL"})
	sess := reg.NewSession()
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"zzz","server":"notion"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, `server "notion"`) {
		t.Fatalf("no-match message should name the server:\n%s", out)
	}
}

// When matches exceed the cap, the result must say so and prompt a narrower
// query, so the model doesn't give up on the tools it can't see.
func TestFindToolsReportsTruncation(t *testing.T) {
	reg := NewRegistry()
	for _, n := range []string{"a__t1", "a__t2", "a__t3", "a__t4", "a__t5", "a__t6", "a__t7", "a__t8", "a__t9", "a__t10"} {
		reg.Register(fakeTool{n, "tool " + n})
	}
	sess := reg.NewSession()
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"a","server":"a"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "of 10 matches") {
		t.Fatalf("truncation notice missing:\n%s", out)
	}
}

// Name matches must break server-hit ties: with query "notion database",
// database tools outrank calendar tools even though every tool on the
// server gets the server-hit score.
func TestRankNameMatchesBreakServerTies(t *testing.T) {
	reg := NewRegistry(
		fakeTool{"notion__list_calendars", "List calendars"},
		fakeTool{"notion__query_database", "Query a database with SQL"},
		fakeTool{"notion__list_events", "List calendar events"},
	)
	res := reg.Match("notion database", "notion")
	if len(res) == 0 || res[0].Name() != "notion__query_database" {
		t.Fatalf("top = %v, want notion__query_database first", res)
	}
}

// Verbose MCP descriptions must be clipped so one tool can't flood the result.
func TestFindToolsClipsDescription(t *testing.T) {
	long := strings.Repeat("word ", 100)
	reg := NewRegistry(fakeTool{"srv__tool", long})
	sess := reg.NewSession()
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"tool","server":"srv"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if strings.Contains(out, strings.Repeat("word ", 100)) {
		t.Fatalf("description not clipped:\n%.200s", out)
	}
	if !strings.Contains(out, "…") {
		t.Fatalf("expected truncation marker:\n%.200s", out)
	}
}

// A query that names only a server is a "list its tools" intent: it should
// return more than the normal cap so search/list tools aren't cut off.
func TestFindToolsServerOnlyQueryUsesLargerCap(t *testing.T) {
	reg := NewRegistry()
	for i := 0; i < 15; i++ {
		reg.Register(fakeTool{fmt.Sprintf("srv__tool%02d", i), "tool"})
	}
	sess := reg.NewSession()
	ctx := WithSession(context.Background(), sess)

	out, err := NewFindToolsTool().Execute(ctx, json.RawMessage(`{"query":"srv"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	count := strings.Count(out, "\n- ")
	if count < 10 {
		t.Fatalf("server-only query returned %d tools, want > 8 (larger cap):\n%s", count, out)
	}
	if !strings.Contains(out, "Scoped to server") {
		t.Fatalf("expected auto-scope notice:\n%s", out)
	}
}
