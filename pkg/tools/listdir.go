package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bytedance/gopkg/util/logger"
)

type FileExtensionSpec struct {
	Extension string `json:"extension"`
	Type      string `json:"type"`
}

type fileExtensionsFile struct {
	Extensions []FileExtensionSpec `json:"extensions"`
}

type FileEntry struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	IsDir bool   `json:"is_dir"`
}

type listDir struct {
	allowedRoot  string
	extensionMap map[string]string
}

func ListDir(allowedRoot string) Tool {
	extMap := make(map[string]string)

	// Unmarshal the embedded JSON bytes into extMap dynamically
	var wrapper fileExtensionsFile
	if err := json.Unmarshal(embeddedExtensions, &wrapper); err == nil {
		for _, spec := range wrapper.Extensions {
			extMap[strings.ToLower(spec.Extension)] = spec.Type
		}
	} else {
		logger.Error("[ERROR] list_dir: failed to unmarshal embedded extensions.json: %v\n", err)
	}

	return listDir{
		allowedRoot:  allowedRoot,
		extensionMap: extMap,
	}
}

func (t listDir) Name() string        { return NameListDir }
func (t listDir) Description() string { return "List files and directories at a given path." }
func (t listDir) Destructive() bool   { return false }
func (t listDir) Schema() json.RawMessage {
	return json.RawMessage(`{
    "type": "object",
    "properties": { "path": { "type": "string", "description": "path relative to the allowed root, use \".\" for the root itself" } },
    "required": ["path"]
  }`)
}

func (t listDir) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	clean := strings.TrimSpace(in.Path)
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimPrefix(clean, "./")

	full := filepath.Join(t.allowedRoot, clean)

	// Guard against directory traversal
	rel, err := filepath.Rel(t.allowedRoot, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path %q is outside allowed root", in.Path)
	}

	entries, err := os.ReadDir(full)
	if err != nil {
		return "", fmt.Errorf("failed to list directory: %w", err)
	}

	var results []FileEntry
	for _, entry := range entries {
		if entry.IsDir() {
			results = append(results, FileEntry{
				Name:  entry.Name(),
				Type:  "Directory",
				IsDir: true,
			})
			continue
		}

		ext := strings.ToLower(filepath.Ext(entry.Name()))
		fileType, ok := t.extensionMap[ext]
		if !ok {
			fileType = "File"
		}

		results = append(results, FileEntry{
			Name:  entry.Name(),
			Type:  fileType,
			IsDir: false,
		})
	}

	bytes, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return "", err
	}

	return string(bytes), nil
}
