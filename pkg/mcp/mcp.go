package mcp

import (
	"fmt"
	"strings"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type namedSession struct {
	name      string
	session   *mcp.ClientSession
	cfg       config.MCPServerRuntime
	overrides map[string]bool
}

type ReloadResult struct {
	Started   []string          `json:"started"`
	Stopped   []string          `json:"stopped"`
	Restarted []string          `json:"restarted"`
	Updated   []string          `json:"updated"`
	Failed    map[string]string `json:"failed"`
}

func ValidateMCPServers(servers []config.MCPServerSpec) error {
	seen := map[string]bool{}
	for i, s := range servers {
		name := strings.TrimSpace(s.Name)
		if name == "" || strings.TrimSpace(s.Command) == "" {
			return fmt.Errorf("server %d: name and command are required", i+1)
		}
		if strings.Contains(name, "__") {
			return fmt.Errorf("server %q: name cannot contain \"__\" (used as tool prefix separator)", name)
		}
		if !nameRe.MatchString(name) {
			return fmt.Errorf("server %q: name may only contain letters, digits, '-' and '_'", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate server name %q", name)
		}
		seen[name] = true
	}
	return nil
}

// Converts persisted config into runtime config.
func FromConfig(in []config.MCPServerSpec) []config.MCPServerRuntime {
	out := make([]config.MCPServerRuntime, len(in))
	for i, s := range in {
		out[i] = config.MCPServerRuntime{Name: s.Name, Command: s.Command, Args: s.Args, Env: s.Env, Destructive: s.Destructive}
	}
	return out
}
