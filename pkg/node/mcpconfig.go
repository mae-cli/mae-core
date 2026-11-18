package node

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

var (
	ErrServerExists   = errors.New("mcp server already exists")
	ErrServerNotFound = errors.New("mcp server not found")
	nameRe            = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// lock, load, apply fn, validate, atomic write.
func mutateMCPServers(maeDir string, fn func([]MCPServer) ([]MCPServer, error)) (NodeConfig, error) {
	saveMu.Lock()
	defer saveMu.Unlock()

	cfg, err := LoadNodeConfig(maeDir)
	if err != nil {
		return NodeConfig{}, err
	}
	servers, err := fn(slices.Clone(cfg.MCPServers))
	if err != nil {
		return NodeConfig{}, err
	}
	if err := ValidateMCPServers(servers); err != nil {
		return NodeConfig{}, err
	}
	cfg.MCPServers = servers

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return NodeConfig{}, err
	}
	tmp, err := os.CreateTemp(maeDir, "config-*.tmp") // 0600 by default
	if err != nil {
		return NodeConfig{}, err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return NodeConfig{}, err
	}
	if err := tmp.Close(); err != nil {
		return NodeConfig{}, err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(maeDir, "config.json")); err != nil {
		return NodeConfig{}, err
	}
	return cfg, nil
}

func SaveMCPServers(maeDir string, servers []MCPServer) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func([]MCPServer) ([]MCPServer, error) { return servers, nil })
}

func AddMCPServer(maeDir string, s MCPServer, replace bool) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func(cur []MCPServer) ([]MCPServer, error) {
		for i := range cur {
			if cur[i].Name == s.Name {
				if !replace {
					return nil, fmt.Errorf("%w: %q (use --force to replace)", ErrServerExists, s.Name)
				}
				cur[i] = s
				return cur, nil
			}
		}
		return append(cur, s), nil
	})
}

func RemoveMCPServer(maeDir, name string) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func(cur []MCPServer) ([]MCPServer, error) {
		i := slices.IndexFunc(cur, func(s MCPServer) bool { return s.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("%w: %q", ErrServerNotFound, name)
		}
		return slices.Delete(cur, i, i+1), nil
	})
}
