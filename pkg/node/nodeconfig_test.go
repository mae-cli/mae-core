package node

import (
	"path/filepath"
	"testing"

	"github.com/mae-cli/mae-core/pkg/config"
)

func TestFinalizeNodeConfigDefaults(t *testing.T) {
	base := config.Config{MaeDir: t.TempDir(), AllowedRoot: ""}
	cfg, err := finalizeNodeConfig(NodeConfig{}, base)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedRoot != filepath.Join(base.MaeDir, "workspaces") {
		t.Fatalf("default = %q", cfg.AllowedRoot)
	}
}

func TestFinalizeNodeConfigRejectsCwdAsAllowedRoot(t *testing.T) {
	maeDir := t.TempDir()
	base := config.Config{MaeDir: maeDir}

	cwd := t.TempDir()
	t.Chdir(cwd) // simulate launching mae from inside a repo

	cfg, err := finalizeNodeConfig(NodeConfig{AllowedRoot: cwd}, base)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(maeDir, "workspaces")
	if cfg.AllowedRoot != want {
		t.Fatalf("allowed_root == cwd: got %q, want fallback %q", cfg.AllowedRoot, want)
	}
}

func TestFinalizeNodeConfigKeepsOutsideRoot(t *testing.T) {
	maeDir := t.TempDir()
	base := config.Config{MaeDir: maeDir}
	t.Chdir(t.TempDir()) // cwd elsewhere

	root := t.TempDir()
	cfg, err := finalizeNodeConfig(NodeConfig{AllowedRoot: root}, base)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowedRoot != root {
		t.Fatalf("outside root should be kept: %q", cfg.AllowedRoot)
	}
}
