package tools

import (
	"context"
	"encoding/json"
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
