package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type replaceInFile struct{ root string }

func ReplaceInFile(root string) Tool {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return replaceInFile{root: root}
}

func (replaceInFile) Name() string      { return NameReplaceInFile }
func (replaceInFile) Destructive() bool { return true }
func (replaceInFile) Description() string {
	return "Edit an existing file by replacing one exact piece of text with new text. " +
		"Use this to fix or change part of a file instead of rewriting it. " +
		"'old' must match the file exactly (including whitespace) and appear once."
}
func (replaceInFile) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "required": ["path", "old", "new"],
  "properties": {
    "path": {"type": "string", "description": "Relative path of the file to edit."},
    "old":  {"type": "string", "description": "Exact existing text to replace. Include enough surrounding lines to be unique."},
    "new":  {"type": "string", "description": "Replacement text."}
  }
}`)
}

// resolveInRoot confines a relative path to root. Reuse your write_file version if it has one.
func resolveInRoot(root, p string) (full, rel string, err error) {
	clean := strings.TrimPrefix(strings.TrimSpace(p), "/")
	full = filepath.Join(root, clean)
	rel, err = filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path %q is outside the workspace", p)
	}
	return full, rel, nil
}

func (t replaceInFile) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct{ Path, Old, New string }
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}
	if in.Old == "" {
		return "", errors.New("'old' must not be empty")
	}
	if in.Old == in.New {
		return "", errors.New("'old' and 'new' are identical; nothing to change")
	}
	full, rel, err := resolveInRoot(t.root, in.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not an existing regular file", in.Path)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	content := string(data)

	switch n := strings.Count(content, in.Old); {
	case n == 0:
		return "", errors.New("'old' text not found. Call read_file and copy the text exactly, including indentation")
	case n > 1:
		return "", fmt.Errorf("'old' matches %d places. Include more surrounding lines so it matches once", n)
	}

	idx := strings.Index(content, in.Old)
	line := strings.Count(content[:idx], "\n") + 1
	updated := content[:idx] + in.New + content[idx+len(in.Old):]

	// Atomic write: temp file in the same dir, then rename.
	tmp, err := os.CreateTemp(filepath.Dir(full), ".mae-edit-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(updated); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	_ = os.Chmod(tmp.Name(), info.Mode().Perm())
	if err := os.Rename(tmp.Name(), full); err != nil {
		return "", err
	}
	return fmt.Sprintf("replaced 1 occurrence in %s at line %d", filepath.ToSlash(rel), line), nil
}
