package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

type shellExec struct{ allowedRoot string }

func ShellExec(allowedRoot string) Tool { return shellExec{allowedRoot} }

func (t shellExec) Name() string { return NameShellExec }
func (t shellExec) Description() string {
	return "Run a shell command in the allowed working directory."
}
func (t shellExec) Destructive() bool { return true }
func (t shellExec) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": { "command": { "type": "string", "description": "shell command to execute" } },
		"required": ["command"]
	}`)
}

func (t shellExec) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("bad args: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", in.Command)
	cmd.Dir = t.allowedRoot
	cmd.WaitDelay = 5 * time.Second

	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("command failed: %w\nstderr: %s", err, errOut.String())
	}

	result := out.String()
	if len(result) == 0 {
		return "Command executed successfully with no output.", nil
	}

	return result, nil
}
