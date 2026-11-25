package task

import (
	"testing"

	"github.com/mae-cli/mae-core/pkg/node"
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
