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

type writeFile struct{ allowedRoot string }

func WriteFile(allowedRoot string) Tool { return writeFile{allowedRoot} }

func (t writeFile) Name() string { return NameWriteFile }

func (t writeFile) Description() string {
	return "Create a new file with the given content. " +
		"To change part of an existing file, use " + NameReplaceInFile + " instead. " +
		"An existing file is only replaced if overwrite is true."
}

// Destructive is true so every write goes through the approval prompt.
func (t writeFile) Destructive() bool { return true }

func (t writeFile) Schema() json.RawMessage {
	return json.RawMessage(`{
    "type": "object",
    "properties": {
      "path": { 
        "type": "string", 
        "description": "Relative workspace path for the target file. MUST NOT be empty." 
      },
      "content": { 
        "type": "string", 
        "description": "Full text content to write into the file." 
      },
      "overwrite": { 
        "type": "boolean", 
        "description": "Set true only to deliberately replace an existing file completely (default false)." 
      }
    },
    "required": ["path", "content"]
  }`)
}

func (t writeFile) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path      string `json:"path"`
		Content   string `json:"content"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	// 1. Guard against empty/whitespace paths before resolving
	cleanPath := strings.TrimSpace(in.Path)
	if cleanPath == "" {
		return "", errors.New("missing or empty 'path' argument in write_file tool call")
	}

	// 2. Resolve relative path against sandbox root
	full, err := resolvePath(t.allowedRoot, cleanPath)
	if err != nil {
		return "", err
	}

	// 3. Inspect target location
	if info, err := os.Lstat(full); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%q exists and is not a regular file", cleanPath)
		}
		if !in.Overwrite {
			return "", fmt.Errorf("%q already exists. To change part of it, call %s, then %s with the exact old text. "+
				"Only pass overwrite=true if you are deliberately replacing the whole file",
				cleanPath, NameReadFile, NameReplaceInFile)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	// 4. Create missing parent directories if path contains folders (e.g. "pkg/utils.py")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", fmt.Errorf("failed to create directory structure for %q: %w", cleanPath, err)
	}

	// 5. Write file contents
	if err := os.WriteFile(full, []byte(in.Content), 0o644); err != nil {
		return "", fmt.Errorf("failed to write file %q: %w", cleanPath, err)
	}

	return fmt.Sprintf("wrote %d bytes to %s", len(in.Content), cleanPath), nil
}
