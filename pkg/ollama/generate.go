package ollama

import (
	"context"
	"fmt"
	"time"
)

// Represents the payload sent to Ollama's /api/generate endpoint.
type generateRequest struct {
	// Core Target & Content
	Model  string `json:"model"`
	Prompt string `json:"prompt,omitempty"`
	System string `json:"system,omitempty"`

	// Generation Tweaks & Modifiers
	Template string `json:"template,omitempty"`
	Context  []int  `json:"context,omitempty"`
	Format   any    `json:"format,omitempty"`
	Think    bool   `json:"think,omitempty"`

	// Runtime & Execution Settings
	Stream    bool         `json:"stream"`
	Options   *chatOptions `json:"options,omitempty"`
	KeepAlive any          `json:"keep_alive,omitempty"`
}

// Represents the payload returned by Ollama's /api/generate endpoint.
type generateResponse struct {
	// Core Content & Reasoning
	Response string `json:"response"`
	Thinking string `json:"thinking,omitempty"`

	// Metadata & Status
	Model      string `json:"model"`
	Done       bool   `json:"done"`
	DoneReason string `json:"done_reason,omitempty"`
	Context    []int  `json:"context,omitempty"` // optional context array returned when done

	// Performance Metrics & Telemetry
	TotalDuration         int64     `json:"total_duration,omitempty"`
	LoadDuration          int64     `json:"load_duration,omitempty"`
	PromptEvalCount       int       `json:"prompt_eval_count,omitempty"`
	PromptEvalCachedCount int       `json:"prompt_eval_cached_count,omitempty"`
	PromptEvalDuration    int64     `json:"prompt_eval_duration,omitempty"`
	EvalCount             int       `json:"eval_count,omitempty"`
	EvalDuration          int64     `json:"eval_duration,omitempty"`
	Logprobs              []Logprob `json:"logprobs,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

// Calls Ollama's single-turn /api/generate completion endpoint
func (c *Client) Generate(ctx context.Context, modelName string, prompt string, system string, opts *chatOptions) (*generateResponse, error) {
	if opts == nil {
		opts = &chatOptions{NumCtx: c.numCtxOrDefault()}
	}

	req := generateRequest{
		Model:     modelName,
		Prompt:    prompt,
		System:    system,
		Stream:    false,
		Think:     false,
		Options:   opts,
		KeepAlive: c.keepAlive,
	}

	resp, err := post[generateRequest, generateResponse](c, ctx, "/api/generate", req)
	if err != nil {
		return nil, fmt.Errorf("generate: %w", err)
	}
	return resp, nil
}
