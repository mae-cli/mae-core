package agent

// Zero value is None, matching the proto comment "UNSPECIFIED defaults to NONE".
type ToolScope int

const (
	ToolScopeUnspecified ToolScope = iota // use the role's default
	ToolScopeAll
	ToolScopeNone
	ToolScopeScoped
)
