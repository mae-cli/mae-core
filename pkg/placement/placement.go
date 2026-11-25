package placement

import (
	"log"
	"strings"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/task"
)

// Selects the best (node, model) pair from nodes. It is pure: no locks,
// no clock, no registry. Callers filter out stale nodes and supply load
// (active + pending tasks per node ID).
func Pick(nodes []*node.Node, req task.StepRequirements, load map[string]int) Result {
	anyOnline := false
	sawToolMiss := false
	sawFitMiss := false
	var best *node.Node
	var bestModelName string
	var bestScore placementScore

	for _, e := range nodes {
		if e == nil || e.Snapshot == nil || !e.Snapshot.OllamaReady {
			log.Printf("placement: skip %s: ollama not ready", entryID(e))
			continue
		}
		info := e.Snapshot
		anyOnline = true

		if !HasTools(info, req.RequiredTools) {
			log.Printf("placement: skip %s: missing required tools %v", e.ID, req.RequiredTools)
			sawToolMiss = true
			continue
		}

		if req.NeedsGPU {
			if info.VramTotalMb == 0 {
				continue
			}
			if req.MinVramMb > 0 && getVRAMFree(info) < req.MinVramMb {
				continue
			}
		}

		model, fitMiss := filterAndSelectModel(info, req)
		if model == nil {
			if fitMiss {
				sawFitMiss = true
			}
			log.Printf("placement: skip %s: no matching model (%d available, fitMiss=%v)", e.ID, len(info.AvailableModels), fitMiss)
			continue
		}

		s := scoreWorker(info, model, req, load[e.ID])
		log.Printf("placement: node=%s model=%s warm=%v fits=%v gpu=%v size=%d free=%d total=%d",
			e.ID, model.Name, s.warm, s.fits, s.gpu,
			ModelFootprintMB(model), getVRAMFree(info), info.VramTotalMb)

		if best == nil || s.betterThan(bestScore, req.PreferCapable) || (s == bestScore && e.ID < best.ID) {
			best, bestModelName, bestScore = e, model.Name, s
		}
	}

	if best == nil {
		switch {
		case !anyOnline:
			return Result{Reason: NoNodesOnline}
		case sawToolMiss:
			return Result{Reason: NoMatchingTool}
		case sawFitMiss:
			return Result{Reason: NoFitMemory}
		default:
			return Result{Reason: NoMatchingModel}
		}
	}

	return Result{
		Node:      best.Clone(),
		ModelName: bestModelName,
		Reason:    PlacementOK,
	}
}

// ─── Exported helpers ─────────────────────────────────────────────────────────

// Reports whether the worker advertises every required tool.
func HasTools(w *node.Snapshot, required []string) bool {
	if len(required) == 0 {
		return true
	}
	have := make(map[string]bool, len(w.ToolNames))
	for _, n := range w.ToolNames {
		have[n] = true
	}
	for _, r := range required {
		if !have[r] {
			return false
		}
	}
	return true
}

// Returns the model's VRAM footprint, falling back to an
// estimate when the reported size is unknown (0).
func ModelFootprintMB(m *node.ModelInfo) int64 {
	return int64(ollama.EstimateModelMB(m.VramMb, m.Params, m.Quant))
}

// Computes a model's high-level routing category from its
// capability flags and name. Shared by manager (persistence) and cluster
// (routing) so both agree on the same classification.
func DeriveCategory(m *node.ModelInfo) agent.IntentCategory {
	if m.IsEmbedding {
		return agent.CategoryEmbedding
	}
	// removed: if m.SupportsThinking { return reasoning }
	name := strings.ToLower(m.Name)
	if strings.Contains(name, "code") || strings.Contains(name, "coder") {
		return agent.CategoryCoding
	}
	return agent.CategoryChat
}

// ─── Model selection ──────────────────────────────────────────────────────────

// Picks the best model matching req that also fits the hardware. fitMiss
// reports that models matched the request but were too big for the free
// memory — the caller turns that into a clear "doesn't fit" error instead
// of silently trying an over-sized model.
func filterAndSelectModel(info *node.Snapshot, req task.StepRequirements) (model *node.ModelInfo, fitMiss bool) {
	if m := selectModel(info, req, true); m != nil {
		return m, false
	}
	for _, m := range info.AvailableModels {
		if modelMatches(m, req) && !fitsHardware(info, m, req.PreferCapable, req.ContextTokens) {
			return nil, true
		}
	}
	return nil, false
}

func selectModel(info *node.Snapshot, req task.StepRequirements, requireFit bool) *node.ModelInfo {
	var best *node.ModelInfo

	for _, m := range info.AvailableModels {
		if !modelMatches(m, req) {
			continue
		}
		if requireFit && !fitsHardware(info, m, req.PreferCapable, req.ContextTokens) {
			continue
		}
		if best == nil {
			best = m
			continue
		}

		mSize := ModelFootprintMB(m)
		bestSize := ModelFootprintMB(best)

		// If PreferCapable is set, pick the larger model
		if req.PreferCapable && mSize > bestSize {
			best = m
			continue
		}

		// If PreferLight is set, pick the smaller model
		if req.PreferLight && mSize < bestSize {
			best = m
			continue
		}
	}

	return best
}

// Reports whether a model satisfies a step's capability requirements.
func modelMatches(m *node.ModelInfo, req task.StepRequirements) bool {
	// Hard check: Embedding isolation
	if m.IsEmbedding && req.Category != "embedding" && req.TargetRole != agent.RoleEmbedding {
		return false
	}

	// Hardware / VRAM headroom checks
	if req.NeedsGPU && m.Status != "loaded" && m.VramMb == 0 {
		return false
	}
	if req.MinVramMb > 0 && m.VramMb < req.MinVramMb {
		return false
	}

	// Category matching (if explicitly requested)
	if req.Category != "" && DeriveCategory(m) != req.Category {
		return false
	}

	// Target Role matching (functional capability check)
	if req.TargetRole != "" && !agent.SupportsRole(m, req.TargetRole) {
		return false
	}

	// Explicit feature requirements
	if req.NeedsThinking && !m.SupportsThinking {
		return false
	}
	if req.NeedsTools && !m.SupportsTools {
		return false
	}

	// Context size checks
	effectiveContext := m.ContextSize
	if effectiveContext == 0 {
		effectiveContext = m.MaxContextTokens
	}
	if req.MinContextTokens > 0 && effectiveContext < req.MinContextTokens {
		return false
	}

	return true
}

// ramFreeMb reports free system RAM in MB, clamped at 0 when over-used.
// 0 also means "unknown" when RamTotalMb is 0.
func ramFreeMb(info *node.Snapshot) uint64 {
	if info.RamTotalMb == 0 || info.RamUsedMb > info.RamTotalMb {
		return 0
	}
	return info.RamTotalMb - info.RamUsedMb
}

// Reports whether a model can run on the node's hardware, accounting for
// weights AND KV cache (context), across both VRAM and system RAM: the GPU
// takes what fits in FREE VRAM, the remainder is offloaded to free system RAM,
// and on CPU-only nodes the whole footprint must fit in RAM. When leaveRoom
// is set, only 60% of the free memory is usable (room for a second model).
// Unknown hardware (no VRAM and no RAM totals) is allowed to attempt;
// known VRAM but unknown RAM checks VRAM only. ctxTokens is the effective
// context window (0 = default num_ctx) used to size the KV reserve.
func fitsHardware(info *node.Snapshot, m *node.ModelInfo, leaveRoom bool, ctxTokens uint64) bool {
	if ctxTokens == 0 {
		ctxTokens = ollama.DefaultNumCtx()
	}
	size := ModelFootprintMB(m) + int64(ollama.EstimateKVMB(m.Params, m.Quant, ctxTokens))
	// Check if size was passed in bytes by mistake (> 1TB in MB units)
	if size > 1_000_000 {
		size = size / (1024 * 1024)
	}
	if info.VramTotalMb == 0 && info.RamTotalMb == 0 {
		return true // hardware unknown: allow the attempt
	}

	freeVRAM := getVRAMFree(info) // 0 on CPU-only nodes
	if leaveRoom {
		freeVRAM = freeVRAM * 60 / 100
	}
	ramKnown := info.RamTotalMb > 0
	freeRAM := ramFreeMb(info)
	if leaveRoom && ramKnown {
		freeRAM = freeRAM * 60 / 100
	}

	vramPart := uint64(size)
	if vramPart > freeVRAM {
		vramPart = freeVRAM
	}
	ramNeeded := uint64(size) - vramPart
	if !ramKnown {
		return ramNeeded == 0 // VRAM-only accounting when RAM totals are unknown
	}
	return ramNeeded <= freeRAM
}

// ─── helpers ────────────────────────────────────────────────────────────

func getVRAMFree(info *node.Snapshot) uint64 {
	if info.VramTotalMb == 0 || info.VramUsedMb > info.VramTotalMb {
		return 0
	}
	return info.VramTotalMb - info.VramUsedMb
}

func isModelLoaded(info *node.Snapshot, modelName string) bool {
	for _, lm := range info.LoadedModels {
		if lm.Name == modelName {
			return true
		}
	}
	return false
}

func entryID(e *node.Node) string {
	if e == nil {
		return "<nil>"
	}
	return e.ID
}
