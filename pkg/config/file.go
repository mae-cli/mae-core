package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// currentConfigVersion is the highest config.json schema version this build understands.
// A config file with a higher version is rejected instead of silently misparsed.
const currentConfigVersion = 1

// errUnsafePerms marks files whose mode bits leak access to group/others.
// InitConfig treats it as a hard error (fail closed), unlike parse warnings.
var errUnsafePerms = errors.New("unsafe file permissions")

// Maps directly to ~/.mae/config.json. Decoding is strict:
// unknown keys, trailing data and future versions are all errors.
type fileConfig struct {
	Version     int             `json:"version,omitempty"`
	Server      serverConfig    `json:"server"`
	AllowedRoot string          `json:"allowed_root,omitempty"`
	NoColor     bool            `json:"no_color,omitempty"`
	MCPServers  []MCPServerSpec `json:"mcp_servers,omitempty"`

	// PlannerThink is "auto" (default), "on" or "off".
	PlannerThink string `json:"planner_think,omitempty"`
	// ThinkBudgetTokens caps streamed thinking per LLM call; 0 = unlimited.
	ThinkBudgetTokens int `json:"think_budget_tokens,omitempty"`
	// ModelKeepAlive is the Ollama keep_alive for warmed models, e.g. "30m" or "-1" (forever).
	ModelKeepAlive string `json:"model_keep_alive,omitempty"`
	// NumCtx overrides the context window (num_ctx) sent to Ollama; 0 = built-in default.
	NumCtx int `json:"num_ctx,omitempty"`
}

type serverConfig struct {
	Port int `json:"port,omitempty"`
}

// checkFilePerms fails closed if an existing file has any of the forbidden
// mode bits set. A missing file is fine (nil).
func checkFilePerms(path string, forbidden os.FileMode, why string) error {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", path, err)
	}
	if perm := fi.Mode().Perm(); perm&forbidden != 0 {
		return fmt.Errorf("%w: %s is %04o, must not be %s", errUnsafePerms, path, perm, why)
	}
	return nil
}

// lineCol converts a 1-based byte offset into a 1-based line/column pair.
func lineCol(data []byte, offset int64) (line, col int) {
	line, col = 1, 1
	for i := int64(0); i < offset && i < int64(len(data)); i++ {
		if data[i] == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return line, col
}

func loadConfigFile(path string) (fileConfig, error) {
	// config.json must not be writable by group/others (e.g. 0666).
	if err := checkFilePerms(path, 0o022, "writable by group or others"); err != nil {
		return fileConfig{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fileConfig{}, err // os.ErrNotExist is handled by the caller as "defaults"
	}

	var cfg fileConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // rejects legacy flat keys and typos like {"prot": ...}
	if err := dec.Decode(&cfg); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			line, col := lineCol(data, syn.Offset)
			return fileConfig{}, fmt.Errorf("parse %s: %w (line %d, column %d)", path, err, line, col)
		}
		return fileConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if dec.More() {
		return fileConfig{}, fmt.Errorf("parse %s: trailing data after the JSON object", path)
	}
	if cfg.Version < 0 || cfg.Version > currentConfigVersion {
		return fileConfig{}, fmt.Errorf("%s: unsupported config version %d (this build supports up to %d)",
			path, cfg.Version, currentConfigVersion)
	}
	return cfg, nil
}
