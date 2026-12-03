package node

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/mae-cli/mae-core/pkg/config"
	localmcp "github.com/mae-cli/mae-core/pkg/mcp"
)

var saveMu sync.Mutex

var (
	errServerExists   = errors.New("mcp server already exists")
	errServerNotFound = errors.New("mcp server not found")
)

// lock, load, apply fn, validate, atomic write.
func mutateMCPServers(maeDir string, fn func([]config.MCPServerSpec) ([]config.MCPServerSpec, error)) (NodeConfig, error) {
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
	if err := localmcp.ValidateMCPServers(servers); err != nil {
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

func SaveMCPServers(maeDir string, servers []config.MCPServerSpec) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func([]config.MCPServerSpec) ([]config.MCPServerSpec, error) { return servers, nil })
}

func AddMCPServer(maeDir string, s config.MCPServerSpec, replace bool) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func(cur []config.MCPServerSpec) ([]config.MCPServerSpec, error) {
		for i := range cur {
			if cur[i].Name == s.Name {
				if !replace {
					return nil, fmt.Errorf("%w: %q (use --force to replace)", errServerExists, s.Name)
				}
				cur[i] = s
				return cur, nil
			}
		}
		return append(cur, s), nil
	})
}

func RemoveMCPServer(maeDir, name string) (NodeConfig, error) {
	return mutateMCPServers(maeDir, func(cur []config.MCPServerSpec) ([]config.MCPServerSpec, error) {
		i := slices.IndexFunc(cur, func(s config.MCPServerSpec) bool { return s.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("%w: %q", errServerNotFound, name)
		}
		return slices.Delete(cur, i, i+1), nil
	})
}
