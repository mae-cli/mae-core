package agent

type IntentCategory string

const (
	CategoryChat      IntentCategory = "chat"      // Direct response, no tools, no DAG
	CategoryCoding    IntentCategory = "coding"    // Complex code generation/refactoring
	CategoryEmbedding IntentCategory = "embedding" // Shell execution, podman, file system tasks
	CategoryReasoning IntentCategory = "reasoning" // Multi-step logic, requires decomposition
)
