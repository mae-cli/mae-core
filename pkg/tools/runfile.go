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

type runFileTool struct {
	baseRunner
}

func PodmanRunFile(allowedRoot string, extraImages ...string) Tool {
	return runFileTool{baseRunner: newBaseRunner(allowedRoot, extraImages...)}
}

func (t runFileTool) Name() string { return "run_file" }

func (t runFileTool) Description() string {
	return "Executes an existing source code file inside the mounted workspace. " +
		"Use this tool whenever a script or program has already been saved to disk. " +
		"Do NOT pass inline code to this tool; provide only the workspace relative path."
}

func (t runFileTool) Destructive() bool { return false }

func (t runFileTool) Schema() json.RawMessage {
	return json.RawMessage(`{
    "type": "object",
    "properties": {
      "path": { 
        "type": "string", 
        "description": "Relative path to an existing file in the workspace (e.g. 'main.py' or 'src/app.go')." 
      },
      "args": { 
        "type": "array", 
        "items": { "type": "string" }, 
        "description": "Optional CLI arguments to pass to the script." 
      },
      "image": { 
        "type": "string", 
        "description": "Optional custom container image. Omit to let the system choose based on file extension." 
      }
    },
    "required": ["path"]
  }`)
}

func (t runFileTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		FilePath string   `json:"path"`
		Args     []string `json:"args"`
		Image    string   `json:"image"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	targetPath := strings.TrimSpace(in.FilePath)
	if targetPath == "" {
		return "", errors.New("'path' parameter is required")
	}

	clean := strings.TrimPrefix(targetPath, "/")
	full := filepath.Join(t.allowedRoot, clean)
	rel, err := filepath.Rel(t.allowedRoot, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q is outside workspace root", targetPath)
	}

	info, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("cannot access file %q: %w", targetPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", targetPath)
	}

	ext := strings.ToLower(filepath.Ext(clean))
	runner, exists := t.runners[ext]
	if !exists && in.Image == "" {
		return "", fmt.Errorf("unsupported file extension %q and no explicit image provided", ext)
	}

	if in.Image != "" {
		runner.Image = in.Image
	}

	f, err := os.Open(full)
	if err != nil {
		if os.IsPermission(err) {
			return "", fmt.Errorf("cannot read %q: permission denied — fix permissions where written", rel)
		}
		return "", fmt.Errorf("cannot access %q: %w", rel, err)
	}
	f.Close()

	if len(runner.RunnerCmd) == 0 {
		if err := os.Chmod(full, 0755); err != nil {
			return "", fmt.Errorf("cannot mark %q executable: %w", rel, err)
		}
	}

	cleanArgs := make([]string, len(in.Args))
	for i, arg := range in.Args {
		cleanArgs[i] = strings.TrimPrefix(strings.TrimSpace(arg), "/")
	}

	execCmd := make([]string, 0, len(runner.RunnerCmd)+1+len(cleanArgs))
	execCmd = append(execCmd, runner.RunnerCmd...)
	execCmd = append(execCmd, "./"+filepath.ToSlash(rel))
	execCmd = append(execCmd, cleanArgs...)

	return t.run(ctx, runner.Image, true, "", execCmd)
}
