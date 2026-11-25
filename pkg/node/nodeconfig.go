package node

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/mae-cli/mae-core/pkg/config"
)

const ManagerNodeID = "__manager__"

type NodeConfig struct {
	AllowedRoot string                 `json:"allowed_root"`
	MCPServers  []config.MCPServerSpec `json:"mcp_servers,omitempty"`

	PlannerThink   string `json:"planner_think,omitempty"`       // "auto" (default), "on" or "off"
	ThinkBudget    int    `json:"think_budget_tokens,omitempty"` // max streamed thinking tokens per LLM call; 0 = unlimited
	ModelKeepAlive string `json:"model_keep_alive,omitempty"`    // Ollama keep_alive for warmed models, e.g. "30m"; "-1" = forever
	NumCtx         int    `json:"num_ctx,omitempty"`             // Ollama num_ctx override; 0 = built-in default
}

func defaultNodeConfig() NodeConfig {
	return NodeConfig{
		// AllowedRoot is inherited from global config unless overridden.
		// No MCP servers by default: opt-in only.
	}
}

// FromConfig builds the node view from the resolved process config.
func FromConfig(c config.Config) NodeConfig {
	return NodeConfig{
		AllowedRoot:    c.AllowedRoot,
		MCPServers:     c.MCPServers,
		PlannerThink:   c.PlannerThink,
		ThinkBudget:    c.ThinkBudget,
		ModelKeepAlive: c.ModelKeepAlive,
		NumCtx:         c.NumCtx,
	}
}

// Reads config.json from the provided maeDir, creating it with
// defaults on first run and inheriting AllowedRoot from global config when unset.
func LoadNodeConfig(maeDir string) (NodeConfig, error) {
	baseCfg, err := config.InitConfig()
	if err != nil {
		return NodeConfig{}, fmt.Errorf("init global config: %w", err)
	}
	return loadNodeConfigWithBase(baseCfg)
}

func loadNodeConfigWithBase(baseCfg config.Config) (NodeConfig, error) {
	configPath := filepath.Join(baseCfg.MaeDir, "config.json")
	data, err := os.ReadFile(configPath)

	if os.IsNotExist(err) {
		cfg := defaultNodeConfig()
		b, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return NodeConfig{}, fmt.Errorf("marshal default config: %w", err)
		}
		if err := os.WriteFile(configPath, b, 0o644); err != nil {
			return NodeConfig{}, fmt.Errorf("write default config: %w", err)
		}
		return finalizeNodeConfig(cfg, baseCfg)
	}
	if err != nil {
		return NodeConfig{}, fmt.Errorf("read config: %w", err)
	}

	var cfg NodeConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return NodeConfig{}, fmt.Errorf("parse config: %w", err)
	}

	return finalizeNodeConfig(cfg, baseCfg)
}

func finalizeNodeConfig(cfg NodeConfig, baseCfg config.Config) (NodeConfig, error) {
	if cfg.AllowedRoot == "" {
		cfg.AllowedRoot = baseCfg.AllowedRoot
	}
	if cfg.PlannerThink == "" {
		cfg.PlannerThink = baseCfg.PlannerThink
	}
	if cfg.ThinkBudget == 0 {
		cfg.ThinkBudget = baseCfg.ThinkBudget
	}
	if cfg.ModelKeepAlive == "" {
		cfg.ModelKeepAlive = baseCfg.ModelKeepAlive
	}
	if cfg.NumCtx == 0 {
		cfg.NumCtx = baseCfg.NumCtx
	}
	if cfg.AllowedRoot == "" {
		cfg.AllowedRoot = filepath.Join(baseCfg.MaeDir, "workspaces")
	}
	cfg.AllowedRoot = filepath.Clean(cfg.AllowedRoot)

	// Guard: the agent must never treat the directory mae was launched
	// from as a workspace (a stray git_commit already landed in mae-core).
	if cwd, err := os.Getwd(); err == nil {
		absRoot, rerr := filepath.Abs(cfg.AllowedRoot)
		absCwd, cerr := filepath.Abs(cwd)
		if rerr == nil && cerr == nil {
			switch {
			case absRoot == absCwd:
				fallback := filepath.Join(baseCfg.MaeDir, "workspaces")
				log.Printf("nodeconfig: allowed_root %s is the current directory; using %s instead", absRoot, fallback)
				cfg.AllowedRoot = fallback
			case strings.HasPrefix(absCwd, absRoot+string(os.PathSeparator)):
				log.Printf("nodeconfig: warning: cwd %s is inside allowed_root %s; per-chat workspaces still live under allowed_root, not in your repo", absCwd, absRoot)
			}
		}
	}
	cfg.AllowedRoot = filepath.Clean(cfg.AllowedRoot)

	if err := os.MkdirAll(cfg.AllowedRoot, 0o755); err != nil {
		return NodeConfig{}, fmt.Errorf("create root workspace: %w", err)
	}
	return cfg, nil
}
