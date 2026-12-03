package ollama

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mae-cli/mae-core/pkg/tools"
)

// -----------------------------------------------------------------------------
// Logprob Types
// -----------------------------------------------------------------------------

type LogprobToken struct {
	Token   string  `json:"token"`
	Logprob float64 `json:"logprob"`
	Bytes   []int   `json:"bytes,omitempty"`
}

type Logprob struct {
	Token       string         `json:"token"`
	Logprob     float64        `json:"logprob"`
	Bytes       []int          `json:"bytes,omitempty"`
	TopLogprobs []LogprobToken `json:"top_logprobs,omitempty"`
}

// -----------------------------------------------------------------------------
// Chat & Request/Response Data Structures
// -----------------------------------------------------------------------------

type ChatMessage struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	Name      string           `json:"name,omitempty"`
	Thinking  string           `json:"thinking,omitempty"`
	ToolCalls []tools.ToolCall `json:"tool_calls,omitempty"`
	Images    []string         `json:"images,omitempty"`
}

type chatOptions struct {
	NumCtx      int      `json:"num_ctx,omitempty"`
	NumPredict  int      `json:"num_predict,omitempty"` // cap output length; -1 = unlimited
	Temperature *float64 `json:"temperature,omitempty"`
}

type chatRequest struct {
	Model     string           `json:"model"`
	Messages  []ChatMessage    `json:"messages"`
	Tools     []tools.ToolSpec `json:"tools,omitempty"`
	Stream    bool             `json:"stream"`
	Think     bool             `json:"think"`
	Options   *chatOptions     `json:"options,omitempty"`
	Format    json.RawMessage  `json:"format,omitempty"` // JSON schema; empty means unconstrained
	KeepAlive any              `json:"keep_alive,omitempty"`
}

type chatResponse struct {
	Model              string      `json:"model"`
	Message            ChatMessage `json:"message"`
	Done               bool        `json:"done"`
	DoneReason         string      `json:"done_reason,omitempty"`
	TotalDuration      int64       `json:"total_duration,omitempty"`
	LoadDuration       int64       `json:"load_duration,omitempty"`
	PromptEvalCount    int         `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64       `json:"prompt_eval_duration,omitempty"`
	EvalCount          int         `json:"eval_count,omitempty"`
	EvalDuration       int64       `json:"eval_duration,omitempty"`
	Logprobs           []Logprob   `json:"logprobs,omitempty"`
	Error              string      `json:"error,omitempty"`
	CreatedAt          time.Time   `json:"created_at"`
}

// -----------------------------------------------------------------------------
// Client Methods
// -----------------------------------------------------------------------------

// Options returns per-request chat options with the client's default context
// window and the given temperature (nil = model default).
func (c *Client) Options(temperature *float64) *chatOptions {
	return &chatOptions{NumCtx: c.numCtxOrDefault(), Temperature: temperature}
}

func (c *Client) Chat(ctx context.Context, modelName string, messages []ChatMessage, tools []tools.ToolSpec, opts *chatOptions) (ChatMessage, error) {
	return c.ChatThink(ctx, modelName, messages, tools, opts, false)
}

func (c *Client) ChatThink(ctx context.Context, modelName string, messages []ChatMessage, tools []tools.ToolSpec, opts *chatOptions, think bool) (ChatMessage, error) {
	if opts == nil {
		opts = &chatOptions{NumCtx: c.numCtxOrDefault()}
	}
	req := chatRequest{
		Model:     modelName,
		Messages:  messages,
		Tools:     tools,
		Stream:    false,
		Think:     think,
		Options:   opts,
		KeepAlive: c.keepAlive,
	}
	resp, err := post[chatRequest, chatResponse](c, ctx, "/api/chat", req)
	if err != nil {
		return ChatMessage{}, fmt.Errorf("chat: %w", err)
	}
	return resp.Message, nil
}
