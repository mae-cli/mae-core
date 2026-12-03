package engine

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/task"
)

func TestPreferCapableForMCP(t *testing.T) {
	chat := task.RequirementsFor(task.ClassificationResult{Category: agent.CategoryChat})
	got := preferCapableForMCP(chat, []string{"notion"})
	if !got.PreferCapable || got.PreferLight {
		t.Fatalf("chat run with MCP servers should prefer capable: %+v", got)
	}

	// no MCP servers: light chat stays light
	got = preferCapableForMCP(chat, nil)
	if got.PreferCapable || !got.PreferLight {
		t.Fatalf("chat without MCP servers should stay light: %+v", got)
	}

	// no tools needed: unchanged
	noTools := chat
	noTools.NeedsTools = false
	got = preferCapableForMCP(noTools, []string{"notion"})
	if got.PreferCapable {
		t.Fatalf("tool-less run must not be forced capable: %+v", got)
	}
}
