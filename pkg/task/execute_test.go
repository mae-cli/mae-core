package task

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/tools"
)

func TestWorkspaceRoot(t *testing.T) {
	cfg := node.NodeConfig{AllowedRoot: "/root/ws"}

	// Workdir set: honored, sanitised, confined under AllowedRoot
	got, err := workspaceRoot(cfg, &Spec{ID: "t1", Workdir: "My Repo!"})
	if err != nil || got != "/root/ws/my-repo" {
		t.Fatalf("workdir set: %q err=%v", got, err)
	}

	// Workdir empty: falls back to WorkspaceKey (chat id)
	got, err = workspaceRoot(cfg, &Spec{ID: "t1", WorkspaceKey: "cli-abc123"})
	if err != nil || got != "/root/ws/cli-abc123" {
		t.Fatalf("workspacekey: %q err=%v", got, err)
	}

	// Workdir must never escape AllowedRoot
	if _, err = workspaceRoot(cfg, &Spec{ID: "t1", Workdir: "../../etc"}); err != nil {
		t.Fatalf("traversal workdir should sanitise, got err=%v", err)
	}
	got, _ = workspaceRoot(cfg, &Spec{ID: "t1", Workdir: "../../etc"})
	if got != "/root/ws/etc" {
		t.Fatalf("traversal confined: %q", got)
	}

	// neither set: SanitizeSlug maps empty to a shared "scratch" dir
	// (existing behaviour — the error branch only fires on impossible input)
	got, err = workspaceRoot(cfg, &Spec{ID: "t1"})
	if err != nil || got != "/root/ws/scratch" {
		t.Fatalf("empty keys: %q err=%v, want /root/ws/scratch", got, err)
	}
}
func TestNeedsWorkspace(t *testing.T) {
	// plain chat turn: read-only tools + find_tools -> no workspace
	if needsWorkspace(append([]string{}, tools.NameGetTime, tools.NameListDir, tools.NameReadFile, tools.NameGrepSearch, tools.NameFindTools)) {
		t.Fatal("read-only chat tools must not create a workspace")
	}
	// MCP-only scope runs server-side -> no workspace
	if needsWorkspace([]string{"notion__search", "find_tools"}) {
		t.Fatal("MCP tool patterns must not create a workspace")
	}
	// anything writable/executable or "*" -> workspace
	for _, active := range [][]string{
		{"*"},
		{tools.NameWriteFile},
		{tools.NameRunCode},
		{tools.NameShellExec},
		{tools.NameGitCommit},
		{tools.NameReadFile, tools.NameCreateDir},
	} {
		if !needsWorkspace(active) {
			t.Fatalf("active=%v should need a workspace", active)
		}
	}
	if needsWorkspace(nil) {
		t.Fatal("no tools -> no workspace")
	}
}
