package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type createDirArgs struct {
	Path string `json:"path"`
}

type createDirTool struct {
	allowedRoot string
}

func CreateDir(allowedRoot string) Tool {
	return &createDirTool{allowedRoot: allowedRoot}
}

func (t *createDirTool) Name() string {
	return NameCreateDir
}

func (t *createDirTool) Description() string {
	return "Creates a new directory at the specified relative path. Do NOT use write_file to create directories."
}

func (t *createDirTool) Schema() json.RawMessage {
	return json.RawMessage(`{
    "type": "object",
    "properties": {
      "path": {
        "type": "string",
        "description": "Directory path to create relative to allowed root."
      }
    },
    "required": ["path"]
  }`)
}

func (t *createDirTool) Destructive() bool {
	return false
}

func (t *createDirTool) Execute(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var args createDirArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	// Clean path input to match list_dir handling
	clean := strings.TrimSpace(args.Path)
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimPrefix(clean, "./")

	targetPath := filepath.Join(t.allowedRoot, clean)

	// Guard against directory traversal
	cleanTarget := filepath.Clean(targetPath)
	cleanRoot := filepath.Clean(t.allowedRoot)
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil || (len(rel) > 0 && strings.HasPrefix(rel, "..")) {
		return "", fmt.Errorf("access denied: path outside allowed root")
	}

	// Prevent overwriting or re-creating existing paths needlessly
	if info, err := os.Stat(cleanTarget); err == nil {
		if info.IsDir() {
			return fmt.Sprintf("Directory already exists: %s", clean), nil
		}
		return "", fmt.Errorf("path exists but is a file: %s", clean)
	}

	if err := os.MkdirAll(cleanTarget, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	return fmt.Sprintf("Successfully created directory: %s", clean), nil
}
