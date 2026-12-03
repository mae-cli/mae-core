package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type runCodeTool struct {
	baseRunner
}

func PodmanRunCode(allowedRoot string, extraImages ...string) Tool {
	return runCodeTool{baseRunner: newBaseRunner(allowedRoot, extraImages...)}
}

func (t runCodeTool) Name() string { return "run_code" }

func (t runCodeTool) Description() string {
	return "Executes raw inline source code directly via standard input. " +
		"Use this ONLY for quick scratchpad evaluations, mathematical computations, or throwaway logic snippets. " +
		"Do NOT use this if the code depends on or interacts with existing files in the workspace; write a file and use 'run_file' instead."
}

func (t runCodeTool) Destructive() bool { return false }

func (t runCodeTool) Schema() json.RawMessage {
	return json.RawMessage(`{
    "type": "object",
    "properties": {
      "code": { 
        "type": "string", 
        "description": "The raw inline source code string to execute." 
      },
      "language": {
        "type": "string",
        "description": "Programming language (e.g., 'python', 'javascript', 'bash', 'go'). Helps pick the right runtime."
      },
      "image": { 
        "type": "string", 
        "description": "Optional custom container image if non-standard runner is required." 
      }
    },
    "required": ["code"]
  }`)
}

func (t runCodeTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Code     string `json:"code"`
		Language string `json:"language"`
		Image    string `json:"image"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	if strings.TrimSpace(in.Code) == "" {
		return "", errors.New("'code' parameter cannot be empty")
	}

	runner := t.resolveRunner(in.Code, in.Language, in.Image)
	if runner.Image == "" {
		return "", errors.New("could not determine runtime image for execution; specify 'language' or 'image'")
	}

	execCmd := runner.RunnerCmd
	if len(execCmd) > 0 {
		lastCmd := execCmd[len(execCmd)-1]
		if (lastCmd == "python" || lastCmd == "python3" || lastCmd == "node") && lastCmd != "-" {
			execCmd = append(execCmd, "-")
		}
	} else {
		execCmd = []string{"python3", "-"}
	}

	// Inline code runs without mounting the workspace
	return t.run(ctx, runner.Image, false, in.Code, execCmd)
}

func (t runCodeTool) resolveRunner(code, language, explicitImage string) RunnerConfig {
	var cfg RunnerConfig
	ext := ".py"

	if language != "" {
		lang := strings.ToLower(strings.TrimSpace(language))
		switch lang {
		case "js", "javascript", "node":
			ext = ".js"
		case "go", "golang":
			ext = ".go"
		case "bash", "sh", "shell":
			ext = ".sh"
		case "py", "python":
			ext = ".py"
		}
	} else {
		// Basic content inference if language wasn't explicitly provided
		if strings.Contains(code, "console.log") || strings.Contains(code, "require(") {
			ext = ".js"
		} else if strings.Contains(code, "package main") && strings.Contains(code, "func main()") {
			ext = ".go"
		} else if strings.HasPrefix(strings.TrimSpace(code), "#!") {
			ext = ".sh"
		}
	}

	if registered, ok := t.runners[ext]; ok {
		cfg = registered
	}

	if explicitImage != "" {
		cfg.Image = explicitImage
	}

	return cfg
}
