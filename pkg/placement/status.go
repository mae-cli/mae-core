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
	NoFitMemory // a model matched the request but exceeds free VRAM/RAM
)

// Transient reports whether the reason may clear on its own (memory freed,
// Ollama restarted) — such placements queue instead of failing immediately.
func (f status) Transient() bool {
	return f == NoFitMemory || f == NoNodesOnline
}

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
	case NoFitMemory:
		return "no installed model fits the free memory (VRAM/RAM)"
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
	case NoFitMemory:
		return "No installed model fits in the free memory on this machine. Pull a smaller model (e.g. a Q4 variant) or free memory, then retry."
	default:
		return f.String()
	}
}
