package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type readFile struct{ allowedRoot string }

func ReadFile(allowedRoot string) Tool { return readFile{allowedRoot} }

func (t readFile) Name() string        { return NameReadFile }
func (t readFile) Description() string { return "Read a text file from the server filesystem." }
func (t readFile) Destructive() bool   { return false }
func (t readFile) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": { "path": { "type": "string", "description": "path relative to the allowed root" } },
		"required": ["path"]
	}`)
}

func (t readFile) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	// Clean whitespace and common relative prefixes
	cleanPath := strings.TrimSpace(in.Path)
	cleanPath = strings.TrimPrefix(cleanPath, "./")

	// Catch empty path arguments explicitly
	if cleanPath == "" {
		return "", fmt.Errorf("path parameter cannot be empty. You must specify a target file path (e.g., 'markdown_example.md')")
	}

	full := filepath.Join(t.allowedRoot, cleanPath)
	rel, err := filepath.Rel(t.allowedRoot, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path %q is outside the allowed root", in.Path)
	}

	// Ensure the target is actually a file, not a directory
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("path %q is a directory, not a file. Use list_dir to inspect directory contents", cleanPath)
	}

	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
