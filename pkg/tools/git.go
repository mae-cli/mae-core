package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runGit(ctx context.Context, root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	full := append([]string{
		"--no-pager",
		"-c", "core.hooksPath=/dev/null", // never run repo hooks
		"-c", "core.fsmonitor=false",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")

	out := &cappedBuffer{max: 32 * 1024}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("git is not installed on this node")
		}
		return "", fmt.Errorf("git %s failed: %w", subcommand(args), err)
	}
	return strings.TrimSpace(out.String()), nil
}

// subcommand skips leading "-c key=value" pairs so errors name the real command.
func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return "?"
}

// ensureRepo makes root its own repository if it isn't one yet. It checks for
// root/.git directly, because rev-parse would also say "yes" when root merely
// sits inside some parent repository.
func ensureRepo(ctx context.Context, root string) error {
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if _, err := runGit(ctx, root, "init"); err != nil {
		return err
	}
	gi := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(gi); os.IsNotExist(err) {
		_ = os.WriteFile(gi, []byte("__pycache__/\n*.pyc\n"), 0o644)
	}
	return nil
}

// gitTool lets all four share one implementation of the Tool interface.
type gitTool struct {
	name, desc  string
	schema      string
	destructive bool
	root        string
	run         func(ctx context.Context, root string, args json.RawMessage) (string, error)
}

func (g gitTool) Name() string            { return g.name }
func (g gitTool) Description() string     { return g.desc }
func (g gitTool) Destructive() bool       { return g.destructive }
func (g gitTool) Schema() json.RawMessage { return json.RawMessage(g.schema) }

// Execute guarantees a repository exists before any git tool runs, so the
// model never sees "not a git repository" and never has to know about git init.
func (g gitTool) Execute(ctx context.Context, a json.RawMessage) (string, error) {
	if err := ensureRepo(ctx, g.root); err != nil {
		return "", err
	}
	return g.run(ctx, g.root, a)
}

func absRoot(r string) string {
	if abs, err := filepath.Abs(r); err == nil {
		return abs
	}
	return r
}

func GitStatus(root string) Tool {
	return gitTool{
		name: NameGitStatus, root: absRoot(root),
		desc:   "Show which files are modified, added or untracked in the project repository.",
		schema: `{"type":"object","properties":{}}`,
		run: func(ctx context.Context, r string, _ json.RawMessage) (string, error) {
			return runGit(ctx, r, "status", "--short", "--branch")
		},
	}
}

func GitDiff(root string) Tool {
	return gitTool{
		name: NameGitDiff, root: absRoot(root),
		desc:   "Show uncommitted changes. Optionally limit to one file with 'path'.",
		schema: `{"type":"object","properties":{"path":{"type":"string","description":"Optional relative file path."}}}`,
		run: func(ctx context.Context, r string, a json.RawMessage) (string, error) {
			var in struct{ Path string }
			_ = json.Unmarshal(a, &in)
			args := []string{"diff", "--no-color"}
			if in.Path != "" {
				_, rel, err := resolveInRoot(r, in.Path)
				if err != nil {
					return "", err
				}
				args = append(args, "--", rel)
			}
			return runGit(ctx, r, args...)
		},
	}
}

func GitLog(root string) Tool {
	return gitTool{
		name: NameGitLog, root: absRoot(root),
		desc:   "Show the most recent commits (hash, date, message).",
		schema: `{"type":"object","properties":{"count":{"type":"integer","description":"How many commits, default 10, max 50."}}}`,
		run: func(ctx context.Context, r string, a json.RawMessage) (string, error) {
			var in struct{ Count int }
			_ = json.Unmarshal(a, &in)
			if in.Count <= 0 || in.Count > 50 {
				in.Count = 10
			}
			out, err := runGit(ctx, r, "log", fmt.Sprintf("-n%d", in.Count), "--date=short", "--pretty=format:%h %ad %s")
			if err != nil && strings.Contains(err.Error(), "does not have any commits yet") {
				return "no commits yet", nil
			}
			return out, err
		},
	}
}

func GitCommit(root string) Tool {
	return gitTool{
		name: NameGitCommit, root: absRoot(root), destructive: true,
		desc: "Stage the given files and commit them with a message. " +
			"List every new or changed file in 'paths'. If 'paths' is omitted, only already-tracked modified files are committed.",
		schema: `{"type":"object","required":["message"],"properties":{
		  "message":{"type":"string","description":"Short commit message, imperative mood."},
		  "paths":{"type":"array","items":{"type":"string"},"description":"Relative paths to stage."}}}`,
		run: func(ctx context.Context, r string, a json.RawMessage) (string, error) {
			var in struct {
				Message string
				Paths   []string
			}
			if err := json.Unmarshal(a, &in); err != nil {
				return "", fmt.Errorf("bad args: %w", err)
			}
			msg := strings.TrimSpace(in.Message)
			if msg == "" || len(msg) > 500 {
				return "", errors.New("message must be 1 to 500 characters")
			}

			add := []string{"add"}
			if len(in.Paths) == 0 {
				add = append(add, "-u") // tracked files only, never sweeps in junk
			} else {
				add = append(add, "--")
				for _, p := range in.Paths {
					_, rel, err := resolveInRoot(r, p)
					if err != nil {
						return "", err
					}
					add = append(add, rel)
				}
			}
			if _, err := runGit(ctx, r, add...); err != nil {
				return "", err
			}

			args := []string{}
			// Only supply an identity if one isn't configured.
			if name, _ := runGit(ctx, r, "config", "user.name"); name == "" {
				args = append(args, "-c", "user.name=MAE", "-c", "user.email=mae@localhost")
			}
			args = append(args, "commit", "-m", msg)
			return runGit(ctx, r, args...)
		},
	}
}
