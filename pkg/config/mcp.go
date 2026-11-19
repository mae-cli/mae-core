package config

// Represents a persisted MCP server definition in configuration files.
type MCPServerSpec struct {
	Name        string            `json:"name"`
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Destructive map[string]bool   `json:"destructive,omitempty"`
}

// Holds the normalized server configuration passed into the MCP runtime.
type MCPServerRuntime struct {
	Name        string
	Command     string
	Args        []string
	Env         map[string]string
	Destructive map[string]bool // per-tool approval overrides, keyed by raw tool name
}
