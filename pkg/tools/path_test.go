package tools

import (
	"path/filepath"
	"testing"
)

func TestResolvePath(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "root", "ws")

	got, err := resolvePath(root, "a/b.txt")
	if err != nil || got != filepath.Join(root, "a", "b.txt") {
		t.Fatalf("got %q err %v", got, err)
	}

	// traversal attempts are rejected
	for _, bad := range []string{"..", "../etc/passwd", "a/../../b"} {
		if _, err := resolvePath(root, bad); err == nil {
			t.Fatalf("path %q must be rejected", bad)
		}
	}

	// absolute paths are confined under the root, not honored as-is
	got, err = resolvePath(root, "/etc/passwd")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(root, "etc", "passwd") {
		t.Fatalf("absolute path escaped root: %q", got)
	}
}
