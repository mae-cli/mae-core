package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const findToolsLimit = 8

type findToolsArgs struct {
	Query string `json:"query"`
}

type findToolsTool struct{} // no registry field: the session carries it

func NewFindToolsTool() Tool { return &findToolsTool{} }

func (t *findToolsTool) Name() string      { return NameFindTools }
func (t *findToolsTool) Destructive() bool { return false }

func (t *findToolsTool) Description() string {
	return "Search available tools by keyword (e.g. 'directory', 'git', 'execute'). " +
		"Matching tools become callable on your next turn."
}

func (t *findToolsTool) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Capability keyword or operation to search for"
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

	found := sess.Search(args.Query, findToolsLimit)
	if len(found) == 0 {
		return "No matching tools found. Try a broader or different keyword.", nil
	}

	var sb strings.Builder
	sb.WriteString("Enabled. These are callable on your next turn:\n")
	for _, t := range found {
		fmt.Fprintf(&sb, "- %s: %s\n", t.Name(), t.Description())
	}
	return sb.String(), nil
}
