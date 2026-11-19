package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mae-cli/mae-core/pkg/config"
)

const ManagerNodeID = "__manager__"

type NodeConfig struct {
	AllowedRoot string                 `json:"allowed_root"`
	Port        int                    `json:"port"`
	MCPServers  []config.MCPServerSpec `json:"mcp_servers,omitempty"`
}

func defaultNodeConfig(maeDir string) NodeConfig {
	return NodeConfig{
		AllowedRoot: filepath.Join(maeDir, "workspace"),
		Port:        50051,
		// No MCP servers by default: opt-in only.
	}
}

// Reads config.json from the provided maeDir, creating it with
// defaults on first run. This manages per-machine identity (model, workspace root).
func LoadNodeConfig(maeDir string) (NodeConfig, error) {
	configPath := filepath.Join(maeDir, "config.json")
	data, err := os.ReadFile(configPath)

	if os.IsNotExist(err) {
		cfg := defaultNodeConfig(maeDir)
		if err := os.MkdirAll(cfg.AllowedRoot, 0o755); err != nil {
			return NodeConfig{}, fmt.Errorf("create workspace: %w", err)
		}
		b, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(configPath, b, 0o644); err != nil {
			return NodeConfig{}, fmt.Errorf("write default config: %w", err)
		}
		return cfg, nil
	}
	if err != nil {
		return NodeConfig{}, fmt.Errorf("read config: %w", err)
	}

	var cfg NodeConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return NodeConfig{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}
