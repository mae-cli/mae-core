package node

import "github.com/mae-cli/mae-core/pkg/tools"

type Snapshot struct {
	CpuPercent  float32
	CpuCores    int32
	RamUsedMb   uint64
	RamTotalMb  uint64
	VramUsedMb  uint64
	VramTotalMb uint64
	Gpus        []GpuInfo

	LoadedModels    []*ModelInfo
	AvailableModels []*ModelInfo
	ModelsHash      string

	OllamaReady bool
	PodmanReady bool

	ToolNames []string
	ToolsHash string
	Tools     []tools.ToolInfo
}
