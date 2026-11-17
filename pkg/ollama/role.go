package ollama

type OllamaRole string

const (
	Assistant OllamaRole = "assistant"
	System    OllamaRole = "system"
	User      OllamaRole = "user"
	Tool      OllamaRole = "tool"
)
