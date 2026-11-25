package ollama

import (
	"strconv"
	"strings"
)

// Converts "4B", "12.2B", "500M" to float billions (e.g. 4.0, 12.2, 0.5)
func parseParamCount(params string) float64 {
	p := strings.TrimSpace(strings.ToUpper(params))
	if p == "" {
		return 999.0 // Unknown sizes rank high/heavy by default
	}

	if before, ok := strings.CutSuffix(p, "B"); ok {
		valStr := before
		if val, err := strconv.ParseFloat(valStr, 64); err == nil {
			return val
		}
	} else if before0, ok0 := strings.CutSuffix(p, "M"); ok0 {
		valStr := before0
		if val, err := strconv.ParseFloat(valStr, 64); err == nil {
			return val / 1000.0 // Convert Millions to Billions
		}
	}

	return 999.0
}

// Estimates bit-width footprint scalar based on quantization tier
func quantMultiplier(quant string) float64 {
	q := strings.ToUpper(quant)
	switch {
	case strings.Contains(q, "Q2") || strings.Contains(q, "IQ2"):
		return 0.35
	case strings.Contains(q, "Q4") || strings.Contains(q, "IQ4"):
		return 0.55 // Default Ollama Q4_K_M footprint (~0.55 GB per B parameters)
	case strings.Contains(q, "Q5") || strings.Contains(q, "IQ5"):
		return 0.68
	case strings.Contains(q, "Q8") || strings.Contains(q, "FP8"):
		return 1.05
	case strings.Contains(q, "FP16") || strings.Contains(q, "F16"):
		return 2.00
	default:
		return 0.60
	}
}

// Returns reported VramMb if loaded, or calculates estimated VRAM footprint if cold.
func EstimateModelMB(vramMb uint64, params, quant string) uint64 {
	if vramMb > 0 {
		return vramMb
	}
	paramsBillions := parseParamCount(params)
	multiplier := quantMultiplier(quant)
	return uint64(paramsBillions * multiplier * 1024.0)
}

// EstimateKVMB approximates the KV-cache footprint in MB for ctxTokens tokens.
// Per-token KV (K+V, f16) is roughly 22KB per billion parameters, scaled by the
// quant multiplier as a proxy for KV quantization. Unknown param counts or a
// zero ctx return 0 (no estimate) — the weights check still applies.
func EstimateKVMB(params, quant string, ctxTokens uint64) uint64 {
	if strings.TrimSpace(params) == "" || ctxTokens == 0 {
		return 0
	}
	paramsBillions := parseParamCount(params)
	if paramsBillions >= 999.0 { // unknown size marker from parseParamCount
		return 0
	}
	perTokenKB := paramsBillions * 22
	return uint64(perTokenKB * float64(ctxTokens) * quantMultiplier(quant) / 1024.0)
}
