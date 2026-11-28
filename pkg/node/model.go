package node

type ModelStatus string

const (
	ModelAvailable ModelStatus = "available"
	ModelLoaded    ModelStatus = "loaded"
)

type ModelInfo struct {
	Name   string
	Family string
	Quant  string
	Params string

	Status      ModelStatus
	VramMb      uint64
	ContextSize uint64
	ContextUsed uint64

	Capabilities []string

	MaxContextTokens uint64
	SupportsThinking bool
	DefaultThinkVal  string
	SupportsTools    bool
	IsEmbedding      bool
}
