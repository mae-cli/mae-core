package engine

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/task"
)

func TestPreferCapableForMCP(t *testing.T) {
	chat := task.RequirementsFor(task.ClassificationResult{Category: agent.CategoryChat})

	// plain chat stays light even when MCP servers exist ("hi" must not
	// load a 26B model)
	got := preferCapableForMCP(chat, []string{"notion"})
	if got.PreferCapable || !got.PreferLight {
		t.Fatalf("chat with MCP servers should stay light: %+v", got)
	}

	// tool-heavy categories prefer the capable model when MCP servers exist
	sysadmin := task.RequirementsFor(task.ClassificationResult{Category: "sysadmin"})
	got = preferCapableForMCP(sysadmin, []string{"notion"})
	if !got.PreferCapable || got.PreferLight {
		t.Fatalf("sysadmin run with MCP servers should prefer capable: %+v", got)
	}

	// no MCP servers: unchanged
	if got := preferCapableForMCP(sysadmin, nil); got.PreferCapable != sysadmin.PreferCapable {
		t.Fatalf("no MCP servers should not change the requirement: %+v", got)
	}

	// no tools needed: unchanged
	noTools := sysadmin
	noTools.NeedsTools = false
	if got := preferCapableForMCP(noTools, []string{"notion"}); got.PreferCapable != sysadmin.PreferCapable {
		t.Fatalf("tool-less run must not be forced capable: %+v", got)
	}
}
