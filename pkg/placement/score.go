package placement

import (
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Compared field by field, in priority order. Higher is
// better in every field, so "lower is better" metrics are negated. Strict
// lexicographic comparison means tiers can never bleed into each other.
type placementScore struct {
	fits    bool
	capable int64 // model size when PreferCapable, else 0
	gpu     bool  // only set when PreferGPU
	warm    bool
	a, b    int64
}

// betterThan compares tier by tier. When preferCapable is set, model size
// outranks warmth (pay one cold load for quality — planner/coding/reasoning);
// otherwise a warm model wins (fast TTFT, no reload thrash).
func (s placementScore) betterThan(o placementScore, preferCapable bool) bool {
	if s.fits != o.fits {
		return s.fits
	}
	if s.gpu != o.gpu {
		return s.gpu
	}
	if preferCapable {
		if s.capable != o.capable {
			return s.capable > o.capable
		}
		if s.warm != o.warm {
			return s.warm
		}
	} else {
		if s.warm != o.warm {
			return s.warm
		}
		if s.capable != o.capable {
			return s.capable > o.capable
		}
	}
	if s.a != o.a {
		return s.a > o.a
	}
	return s.b > o.b
}

func scoreWorker(
	info *node.Snapshot,
	model *node.ModelInfo,
	req task.StepRequirements,
	activeTasks int,
) placementScore {
	warm := isModelLoaded(info, model.Name)
	free := int64(getVRAMFree(info))
	size := ModelFootprintMB(model)
	if size > 1_000_000 { // Unit mismatch guard (Bytes -> MB)
		size = size / (1024 * 1024)
	}
	active := int64(activeTasks)
	hasGPU := info.VramTotalMb > 0

	s := placementScore{
		warm: warm,
		fits: warm || fitsHardware(info, model, false, req.ContextTokens),
		gpu:  req.PreferGPU && hasGPU,
	}
	if req.PreferCapable {
		s.capable = size
	}

	switch {
	case req.PreferLight:
		s.a, s.b = -size, -active
	case req.PreferCapable:
		s.a, s.b = size, -active // Largest footprint wins when capable is preferred
	case req.NeedsGPU:
		s.a, s.b = -active, free // Prioritize least active tasks first, then available headroom
	default:
		s.a, s.b = -active, free
	}
	return s
}
