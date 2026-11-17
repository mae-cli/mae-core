package tools

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var slugRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// SanitizeSlug makes a folder name safe: no separators, no "..", bounded length.
func SanitizeSlug(s string) string {
	s = slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-.")
	if s == "" || len(s) > 64 {
		return "scratch"
	}
	return s
}

// EnsureWorkdir creates the folder, and on first creation makes it a git repo
// with a .gitignore. Git failures are non-fatal: the git tools also call ensureRepo.
func EnsureWorkdir(ctx context.Context, root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return nil
	}
	if _, err := runGit(ctx, root, "init"); err != nil {
		return nil // git missing or failed; tools report it later
	}
	gi := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(gi); os.IsNotExist(err) {
		_ = os.WriteFile(gi, []byte("__pycache__/\n*.pyc\n"), 0o644)
	}
	return nil
}
