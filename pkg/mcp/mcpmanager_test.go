package mcp

import (
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP tools must fail closed: destructive unless proven read-only.
func TestIsDestructiveFailsClosed(t *testing.T) {
	plain := &mcpsdk.Tool{Name: "do_thing"}
	if !isDestructive(plain, nil) {
		t.Fatal("no annotation, no override: must be destructive (fail closed)")
	}
	if !isDestructive(plain, map[string]bool{}) {
		t.Fatal("empty overrides: must still be destructive")
	}

	readOnly := &mcpsdk.Tool{Name: "read", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true}}
	if isDestructive(readOnly, nil) {
		t.Fatal("ReadOnlyHint=true must be non-destructive (allowlisted read-only)")
	}

	// explicit config overrides win over annotations, both ways
	if !isDestructive(readOnly, map[string]bool{"read": true}) {
		t.Fatal("override true must win over ReadOnlyHint")
	}
	if isDestructive(plain, map[string]bool{"do_thing": false}) {
		t.Fatal("override false must allow the tool")
	}

	// overrides are per tool name
	if !isDestructive(&mcpsdk.Tool{Name: "other"}, map[string]bool{"do_thing": false}) {
		t.Fatal("override for a different tool must not leak")
	}
}
