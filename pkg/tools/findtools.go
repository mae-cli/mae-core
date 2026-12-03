package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const findToolsLimit = 8

// A query that names only a server (e.g. "notion") is a "list this server's
// tools" intent, where every tool ties on score — allow a bigger list there,
// since descriptions/schemas are clipped and the result stays compact.
const findToolsServerListLimit = 20

// Per-tool budgets in the find_tools result, so a verbose description or a
// large input schema can't push the useful entries out of the capped output.
const (
	findToolsSchemaChars = 300
	findToolsDescChars   = 150
)

type findToolsArgs struct {
	Query  string `json:"query"`
	Server string `json:"server,omitempty"`
}

type findToolsTool struct{} // no registry field: the session carries it

func NewFindToolsTool() Tool { return &findToolsTool{} }

func (t *findToolsTool) Name() string      { return NameFindTools }
func (t *findToolsTool) Destructive() bool { return false }

func (t *findToolsTool) Description() string {
	return "Search available tools by keyword (e.g. 'directory', 'git', 'execute'). " +
		"If the query names an MCP server, the search is scoped to that server automatically; pass \"server\" to force it. " +
		"Matching tools become callable on your next turn — call the best match immediately after."
}

func (t *findToolsTool) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Capability keyword or operation to search for"
    },
    "server": {
      "type": "string",
      "description": "Optional MCP server name to restrict the search to (e.g. \"github\")"
    }
  },
  "required": ["query"]
}`)
}

func (t *findToolsTool) Execute(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var args findToolsArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if strings.TrimSpace(args.Query) == "" {
		return "", errors.New("query must not be empty")
	}

	sess := SessionFrom(ctx)
	if sess == nil {
		return "", errors.New("find_tools: no session in context")
	}

	// If the caller didn't name a server but the query does (e.g. "github
	// todo"), scope to that server automatically so its tools don't get
	// crowded out by every other server.
	server := strings.TrimSpace(args.Server)
	autoScoped := false
	if server == "" {
		if s := serverFromQuery(args.Query, sess.reg.Names()); s != "" {
			server, autoScoped = s, true
		}
	}

	limit := findToolsLimit
	if autoScoped {
		limit = findToolsServerListLimit
	}
	found, total := sess.Search(args.Query, server, limit)
	if len(found) == 0 {
		if server != "" {
			return fmt.Sprintf("No matching tools on server %q. Servers available: %s. Try a broader keyword, or omit \"server\" to search all servers.",
				server, strings.Join(MCPServers(sess.reg.Names()), ", ")), nil
		}
		return fmt.Sprintf("No matching tools found. Servers available: %s. Try a broader or different keyword.",
			strings.Join(MCPServers(sess.reg.Names()), ", ")), nil
	}

	var sb strings.Builder
	if autoScoped {
		fmt.Fprintf(&sb, "Scoped to server %q (named in the query). ", server)
	}
	sb.WriteString("Enabled. Call the best match NOW on your next turn:\n")
	for _, t := range found {
		fmt.Fprintf(&sb, "- %s: %s\n  input: %s\n", t.Name(), clipLine(t.Description(), findToolsDescChars), compactSchema(t.Schema()))
	}
	if total > len(found) {
		fmt.Fprintf(&sb, "Showing %d of %d matches%s — add a keyword (e.g. \"query\", \"database\", \"page\") to narrow.\n",
			len(found), total, scopeSuffix(server))
	}
	return sb.String(), nil
}

func scopeSuffix(server string) string {
	if server == "" {
		return ""
	}
	return fmt.Sprintf(" on server %q", server)
}

// serverFromQuery returns the connected server whose name appears as a word
// in the query, or "" if none does.
func serverFromQuery(query string, names []string) string {
	servers := MCPServers(names)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		w = strings.Trim(w, ".,;:!?\"'")
		for _, s := range servers {
			if w == s {
				return s
			}
		}
	}
	return ""
}

// clipLine collapses a description to one line and truncates it, so verbose
// MCP tool docs can't flood the find_tools result.
func clipLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// compactSchema renders a tool's input schema on one line, truncated, so the
// model sees the parameter names/types it needs to build a valid call.
func compactSchema(schema json.RawMessage) string {
	var v any
	s := string(schema)
	if err := json.Unmarshal(schema, &v); err != nil {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return s
	}
	s = string(b)
	if len(s) > findToolsSchemaChars {
		s = s[:findToolsSchemaChars] + "…"
	}
	return s
}
