package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// Maps directly to ~/.mae/config.json
type fileConfig struct {
	AllowedRoot string          `json:"allowed_root"`
	Port        int             `json:"port"`
	NoColor     bool            `json:"no_color"`
	MCPServers  []MCPServerSpec `json:"mcp_servers"`
}

func loadConfigFile(path string) (fileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fileConfig{}, err
	}

	var cfg fileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fileConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}
