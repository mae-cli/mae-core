package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTool struct {
	name, rawName, desc string
	schema              json.RawMessage
	destructive         bool
	session             *mcp.ClientSession
}

const callTimeout = 2 * time.Minute

func (t *mcpTool) Name() string            { return t.name }
func (t *mcpTool) Description() string     { return t.desc }
func (t *mcpTool) Schema() json.RawMessage { return t.schema }
func (t *mcpTool) Destructive() bool       { return t.destructive }

func (t *mcpTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var a map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := t.session.CallTool(ctx, &mcp.CallToolParams{Name: t.rawName, Arguments: a})
	if err != nil {
		return "", fmt.Errorf("rpc call failed for %s: %w", t.name, err)
	}

	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	if res.IsError {
		return "", errors.New(sb.String())
	}
	return sb.String(), nil
}
