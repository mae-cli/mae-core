package tools

import "strings"

const mcpSep = "__"

// Reports whether a tool name is namespaced as server__tool.
func isMCP(name string) bool { return strings.Contains(name, mcpSep) }

// Filters out MCP tools.
func BuiltinNames(names []string) []string {
	var out []string
	for _, n := range names {
		if !isMCP(n) {
			out = append(out, n)
		}
	}
	return out
}

// Returns the distinct server prefixes in a list of tool names.
func MCPServers(names []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		if i := strings.Index(n, mcpSep); i > 0 {
			if s := n[:i]; !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}
