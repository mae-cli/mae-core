package ollama

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Internal API response structure for 'ollama ps'
type psResponse struct {
	Models []struct {
		Name     string `json:"name"`
		Model    string `json:"model"`
		Size     uint64 `json:"size"`
		SizeVram uint64 `json:"size_vram"`
	} `json:"models"`
}

// Internal API response structure for 'ollama tags'
type tagsResponse struct {
	Models []struct {
		Name    string `json:"name"`
		Size    uint64 `json:"size"`
		Details struct {
			ParameterSize     string `json:"parameter_size"`
			QuantizationLevel string `json:"quantization_level"`
		} `json:"details"`
	} `json:"models"`
}

// Internal API request payload for 'ollama show'
type showModelRequest struct {
	Name string `json:"name"`
}

// Internal API payloads for loading a model without generating anything.
type generateReq struct {
	Model     string         `json:"model"`
	Stream    bool           `json:"stream"`
	KeepAlive any            `json:"keep_alive,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}

type generateResp struct {
	Done       bool   `json:"done"`
	DoneReason string `json:"done_reason"`
}

// Describes a model available locally on disk.
type AvailableModel struct {
	Name          string `json:"name"`
	SizeBytes     uint64 `json:"size_bytes"`     // Total size on disk in bytes
	ParameterSize string `json:"parameter_size"` // e.g., "8.0B", "12.2B", "27.4B"
	QuantLevel    string `json:"quant_level"`    // e.g., "Q4_K_M"
}

// Describes a model currently loaded in VRAM.
type RunningModel struct {
	Name      string `json:"name"`
	VramBytes uint64 `json:"vram_bytes"`
	SizeBytes uint64 `json:"size_bytes"`
}

// Returns the VRAM usage in megabytes
func (m RunningModel) VramMB() float64 {
	return float64(m.VramBytes) / (1024 * 1024)
}

// Returns the total model size in megabytes
func (m RunningModel) SizeMB() float64 {
	return float64(m.SizeBytes) / (1024 * 1024)
}

// Contains basic metadata breakdown for a model
type ModelSummaryDetails struct {
	Format            string   `json:"format"`
	Family            string   `json:"family"`
	Families          []string `json:"families"`
	ParameterSize     string   `json:"parameter_size"`
	QuantizationLevel string   `json:"quantization_level"`
}

// Contains complete metadata, modelfile configuration, and raw model parameters
type ModelDetails struct {
	Capabilities []string            `json:"capabilities"`
	Modelfile    string              `json:"modelfile"`
	Parameters   string              `json:"parameters"`
	Template     string              `json:"template"`
	Details      ModelSummaryDetails `json:"details"`
	ModelInfo    map[string]any      `json:"model_info"`
}

// Returns the names and full hardware metadata of all models available on disk.
func (c *Client) GetModels(ctx context.Context) ([]AvailableModel, error) {
	resp, err := get[tagsResponse](c, ctx, "/api/tags")
	if err != nil {
		return nil, fmt.Errorf("get models: %w", err)
	}

	models := make([]AvailableModel, 0, len(resp.Models))
	for _, m := range resp.Models {
		models = append(models, AvailableModel{
			Name:          m.Name,
			SizeBytes:     m.Size,
			ParameterSize: m.Details.ParameterSize,
			QuantLevel:    m.Details.QuantizationLevel,
		})
	}
	// Sort models in alphabetical order
	sort.Slice(models, func(i, j int) bool { return models[i].Name < models[j].Name })
	return models, nil
}

// Returns all models currently loaded
func (c *Client) GetRunningModels(ctx context.Context) ([]RunningModel, error) {
	resp, err := get[psResponse](c, ctx, "/api/ps")
	if err != nil {
		return nil, fmt.Errorf("get running models: %w", err)
	}

	models := make([]RunningModel, 0, len(resp.Models))
	for _, m := range resp.Models {
		models = append(models, RunningModel{
			Name:      m.Name,
			VramBytes: m.SizeVram,
			SizeBytes: m.Size,
		})
	}

	// Sort models in alphabetical order
	sort.Slice(models, func(i, j int) bool { return models[i].Name < models[j].Name })
	return models, nil
}

// Returns full metadata (modelfile, template, details) for a given model.
func (c *Client) GetModelDetails(ctx context.Context, modelName string) (*ModelDetails, error) {
	req := showModelRequest{Name: modelName}
	resp, err := post[showModelRequest, ModelDetails](c, ctx, "/api/show", req)
	if err != nil {
		return nil, fmt.Errorf("show model %q: %w", modelName, err)
	}
	return resp, nil
}

// Ollama reports "llama3" as "llama3:latest", so compare normalised tags.
func normaliseTag(m string) string {
	if !strings.Contains(m[strings.LastIndex(m, "/")+1:], ":") {
		return m + ":latest"
	}
	return m
}

// Reports whether the model is currently resident in memory.
func (c *Client) IsLoaded(ctx context.Context, model string) (bool, error) {
	running, err := c.GetRunningModels(ctx)
	if err != nil {
		return false, err
	}
	want := normaliseTag(model)
	for _, m := range running {
		if normaliseTag(m.Name) == want {
			return true, nil
		}
	}
	return false, nil
}

// Loads a model by sending a generate request with no prompt, and returns
// how long the load took. opts and keepAlive must match what the agent sends on
// real requests, otherwise Ollama may reload the model on the first real call.
func (c *Client) Warm(ctx context.Context, model string, opts map[string]any, keepAlive any) (time.Duration, error) {
	start := time.Now()
	_, err := post[generateReq, generateResp](c, ctx, "/api/generate",
		generateReq{Model: model, Stream: false, Options: opts, KeepAlive: keepAlive})
	return time.Since(start), err
}
