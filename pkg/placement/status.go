package placement

import (
	"fmt"
)

type status int

const (
	PlacementOK status = iota
	NoNodesOnline
	NoMatchingModel
	NoMatchingTool
	NoMatchingGPU
)

func (f status) String() string {
	switch f {
	case PlacementOK:
		return "ok"
	case NoNodesOnline:
		return "no nodes online (is Ollama running?)"
	case NoMatchingModel:
		return "no installed model fits this request"
	case NoMatchingTool:
		return "a required tool is unavailable"
	case NoMatchingGPU:
		return "no GPU with enough free VRAM"
	default:
		return fmt.Sprintf("unknown(%d)", int(f))
	}
}

// For end users, where String is for logs.
func (f status) Message() string {
	switch f {
	case NoNodesOnline:
		return "Ollama isn't running. Start it and try again."
	case NoMatchingModel:
		return "No installed model fits this request. Pull one with `ollama pull <model>`."
	case NoMatchingTool:
		return "A tool this task needs isn't available."
	case NoMatchingGPU:
		return "This task needs a GPU with more free memory than is available."
	default:
		return f.String()
	}
}
