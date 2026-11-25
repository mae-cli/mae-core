package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeFileArgs(path, content string, overwrite bool) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"path": path, "content": content, "overwrite": overwrite})
	return b
}

func TestWriteFileCreatesParentDirs(t *testing.T) {
	root := t.TempDir()
	tool := WriteFile(root)

	out, err := tool.Execute(context.Background(), writeFileArgs("pkg/utils/helpers.py", "print('hi')", false))
	if err != nil {
		t.Fatalf("write into nested new dirs: %v (%s)", err, out)
	}
	got, err := os.ReadFile(filepath.Join(root, "pkg", "utils", "helpers.py"))
	if err != nil || string(got) != "print('hi')" {
		t.Fatalf("file content = %q err=%v", got, err)
	}
}

func TestWriteFileGuards(t *testing.T) {
	root := t.TempDir()
	tool := WriteFile(root)
	ctx := context.Background()

	// empty path rejected
	if _, err := tool.Execute(ctx, writeFileArgs("  ", "x", false)); err == nil {
		t.Fatal("empty path must fail")
	}
	// traversal rejected
	if _, err := tool.Execute(ctx, writeFileArgs("../evil.txt", "x", false)); err == nil {
		t.Fatal("path outside root must fail")
	}

	// existing file requires overwrite=true
	if _, err := tool.Execute(ctx, writeFileArgs("a.txt", "one", false)); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(ctx, writeFileArgs("a.txt", "two", false)); err == nil {
		t.Fatal("overwrite without overwrite=true must fail")
	}
	if _, err := tool.Execute(ctx, writeFileArgs("a.txt", "two", true)); err != nil {
		t.Fatalf("overwrite=true should succeed: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != "two" {
		t.Fatalf("content = %q, want two", got)
	}

	// a directory is not a regular file
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(ctx, writeFileArgs("d", "x", true)); err == nil {
		t.Fatal("writing over a directory must fail")
	}
}
