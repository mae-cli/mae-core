package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const findToolsLimit = 8

// Per-tool schema budget in the find_tools result, so a large input schema
// can't push the useful entries out of the (already capped) tool output.
const findToolsSchemaChars = 300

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
		"Pass \"server\" (the MCP server's name, e.g. \"github\") to search only that server's tools, so they don't get crowded out by other servers. " +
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

	found := sess.Search(args.Query, args.Server, findToolsLimit)
	if len(found) == 0 {
		if args.Server != "" {
			return fmt.Sprintf("No matching tools on server %q. Try a broader keyword, or omit \"server\" to search all servers.", args.Server), nil
		}
		return "No matching tools found. Try a broader or different keyword.", nil
	}

	var sb strings.Builder
	sb.WriteString("Enabled. Call the best match NOW on your next turn:\n")
	for _, t := range found {
		fmt.Fprintf(&sb, "- %s: %s\n  input: %s\n", t.Name(), t.Description(), compactSchema(t.Schema()))
	}
	return sb.String(), nil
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
