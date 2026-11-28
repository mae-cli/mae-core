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

// Trims, dedupes, and resolves "*" mixed with named tools
// (SpecsFor only treats "*" as a wildcard when it is the sole entry).
func CleanTools(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		if t == "*" {
			return []string{"*"}
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
