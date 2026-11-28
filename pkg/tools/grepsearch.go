package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type grepArgs struct {
	Query string `json:"query"`
	Path  string `json:"path,omitempty"` // Optional subfolder to search in
}

type grepTool struct {
	allowedRoot string
}

func GrepSearch(allowedRoot string) Tool {
	return &grepTool{allowedRoot: allowedRoot}
}

func (t *grepTool) Name() string {
	return NameGrepSearch
}

func (t *grepTool) Description() string {
	return "Search for a text pattern or keyword across files in the directory tree. Returns matching file paths and line numbers."
}

func (t *grepTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"query": {
				"type": "string",
				"description": "Text or keyword to search for"
			},
			"path": {
				"type": "string",
				"description": "Relative directory path to search within (defaults to current root '.')"
			}
		},
		"required": ["query"]
	}`)
}

func (t *grepTool) Destructive() bool {
	return false
}

func (t *grepTool) Execute(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var args grepArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	searchRoot := t.allowedRoot
	if args.Path != "" {
		searchRoot = filepath.Join(t.allowedRoot, filepath.Clean(args.Path))
	}

	var results []string
	maxResults := 50 // Cap output size to protect context limit

	err := filepath.WalkDir(searchRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			// Skip hidden directories like .git or node_modules
			if d.IsDir() && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}

		// Only search regular files under 1MB to avoid binary/large log stalls
		info, err := d.Info()
		if err != nil || info.Size() > 1024*1024 {
			return nil
		}

		file, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer file.Close()

		relPath, _ := filepath.Rel(t.allowedRoot, path)
		scanner := bufio.NewScanner(file)
		lineNum := 1

		for scanner.Scan() {
			if len(results) >= maxResults {
				return filepath.SkipAll
			}

			line := scanner.Text()
			if strings.Contains(line, args.Query) {
				results = append(results, fmt.Sprintf("%s:%d: %s", relPath, lineNum, strings.TrimSpace(line)))
			}
			lineNum++
		}
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("reading %s: %w", relPath, err)
		}
		return nil
	})

	if err != nil && err != filepath.SkipAll {
		return "", fmt.Errorf("search error: %w", err)
	}

	if len(results) == 0 {
		return "No matches found.", nil
	}

	return strings.Join(results, "\n"), nil
}
