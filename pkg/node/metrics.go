// TODO: review
package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mae-cli/mae-core/pkg/ollama"
	"github.com/mae-cli/mae-core/pkg/podman"
	"github.com/mae-cli/mae-core/pkg/sysinfo"
)

// Handles installed models on disk (runs on boot & on model pull/delete)
func CollectStaticManifest(ctx context.Context, info *Snapshot, ollamaClient *ollama.Client) {
	available, err := ollamaClient.GetModels(ctx)
	if err != nil {
		log.Printf("manifest: GetModels failed, keeping previous list: %v", err)
		return
	}

	models := make([]*ModelInfo, 0, len(available))
	for _, m := range available {
		details, err := ollamaClient.GetModelDetails(ctx, m.Name)
		if err != nil {
			log.Printf("manifest: GetModelDetails failed for %s: %v", m.Name, err)
			// Fallback with minimal info if /api/show fails
			models = append(models, &ModelInfo{
				Name:   m.Name,
				VramMb: uint64(m.SizeBytes / 1024 / 1024),
				Status: "available",
				Quant:  m.QuantLevel,
				Params: m.ParameterSize,
			})
			continue
		}

		// Extract capabilities, context limits, and routing flags
		modelInfo := extractModelInfoFromDetails(m, details)
		models = append(models, &modelInfo)
	}

	info.AvailableModels = models
	info.ModelsHash = computeModelHashFromOllama(available)
}

var (
	hashMu       sync.Mutex
	lastHashTime time.Time
	cachedHash   string
)

// Handles things that change second-by-second
func CollectDynamicTelemetry(ctx context.Context, info *Snapshot, ollamaClient *ollama.Client) {
	// --- 1. Fast Cached Engine Readiness Checks ---
	info.OllamaReady = ollama.IsOllamaRunning() // Ensure this is also cached or lightweight
	info.PodmanReady = podman.IsRunning()       // Uses the new 10s cached probe

	// --- 2. System Resource Usage ---
	if pct, err := sysinfo.CpuPercentDirect(); err == nil && pct > 0 {
		info.CpuPercent = pct
	}
	if ms, err := sysinfo.ReadMemStat(); err == nil {
		info.RamUsedMb = ms.UsedMB
		info.RamTotalMb = ms.TotalMB
	}

	if gpus := CollectGpuInfo(ctx); len(gpus) > 0 {
		info.Gpus = gpus
		var totalUsed, totalTotal uint64
		for _, g := range gpus {
			totalUsed += g.VramUsedMb
			totalTotal += g.VramTotalMb
		}
		info.VramUsedMb = totalUsed
		info.VramTotalMb = totalTotal
	}

	// --- 3. Ollama Models (Throttled Hash Computation) ---
	if info.OllamaReady && ollamaClient != nil {
		// Fast VRAM check (/api/ps) - OK to run frequently
		running, err := ollamaClient.GetRunningModels(ctx)
		if err == nil {
			loaded := make([]*ModelInfo, 0, len(running))
			for _, rm := range running {
				loaded = append(loaded, &ModelInfo{
					Name:   rm.Name,
					VramMb: uint64(math.Round(rm.VramMB())),
					Status: ModelLoaded,
				})
			}
			info.LoadedModels = loaded
		}

		// Throttle on-disk model listing & hash computation. 5s so a warming
		// ollama (models appearing right after startup) is noticed quickly.
		hashMu.Lock()
		if time.Since(lastHashTime) > 5*time.Second {
			available, err := ollamaClient.GetModels(ctx)
			if err == nil {
				cachedHash = computeModelHashFromOllama(available)
			}
			lastHashTime = time.Now()
		}
		info.ModelsHash = cachedHash
		hashMu.Unlock()
	} else {
		info.LoadedModels = nil
		info.AvailableModels = nil
		info.ModelsHash = ""
	}
}

func computeModelHashFromOllama(models []ollama.AvailableModel) string {
	if len(models) == 0 {
		return "empty"
	}
	keys := make([]string, 0, len(models))
	for _, m := range models {
		keys = append(keys, fmt.Sprintf("%s:%d", m.Name, m.SizeBytes))
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// Extracts static routing metrics and telemetry flags
// from Ollama's /api/show response.
func extractModelInfoFromDetails(m ollama.AvailableModel, details *ollama.ModelDetails) ModelInfo {
	info := ModelInfo{
		Name:         m.Name,
		VramMb:       uint64(m.SizeBytes / 1024 / 1024),
		Status:       "available",
		Quant:        m.QuantLevel,
		Params:       m.ParameterSize,
		Capabilities: details.Capabilities,
		Family:       details.Details.Family,
	}

	// Fallback family check if top-level family is empty
	if info.Family == "" && len(details.Details.Families) > 0 {
		info.Family = details.Details.Families[0]
	}

	// 1. Parse raw capability strings from Ollama
	for _, cap := range details.Capabilities {
		c := strings.ToLower(cap)
		switch c {
		case "thinking":
			info.SupportsThinking = true
		case "tools":
			info.SupportsTools = true
		case "embedding":
			info.IsEmbedding = true
		}
	}

	// 2. Extract max_context_tokens dynamically from ModelInfo map (*.context_length)
	var maxCtx uint64 = 4096 // Fallback default context size
	if details.ModelInfo != nil {
		for k, v := range details.ModelInfo {
			if strings.HasSuffix(k, ".context_length") {
				switch val := v.(type) {
				case float64:
					maxCtx = uint64(val)
				case int64:
					maxCtx = uint64(val)
				case uint64:
					maxCtx = val
				}
				break
			}
		}
	}
	info.MaxContextTokens = maxCtx
	info.ContextSize = maxCtx // Initialize configured context size to max limit

	// 3. Heuristic / Config checks for Thinking & Embedding models
	if strings.Contains(details.Template, "<think>") || strings.Contains(details.Modelfile, "think") {
		info.SupportsThinking = true
	}

	// Detect embedding models via name/family if capability tag was omitted by older Ollama builds
	if strings.Contains(strings.ToLower(m.Name), "embed") || info.Family == "nomic-bert" || info.Family == "bert" {
		info.IsEmbedding = true
	}

	return info
}
