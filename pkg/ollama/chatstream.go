package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mae-cli/mae-core/pkg/tools"
)

// Receives deltas as they arrive. Either field may be nil.
// Callbacks run on the request goroutine, so keep them fast and non-blocking.
type StreamHandler struct {
	OnContent  func(delta string)
	OnThinking func(delta string)
}

// ChatThink with stream:true and returns the same assembled
// message. Cancelling ctx closes the connection, which stops generation.
func (c *Client) ChatStream(
	ctx context.Context,
	modelName string,
	messages []ChatMessage,
	toolSpecs []tools.ToolSpec,
	opts *chatOptions,
	think bool,
	format json.RawMessage,
	h StreamHandler,
) (ChatMessage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts == nil {
		opts = &chatOptions{NumCtx: c.numCtxOrDefault()}
	}

	payload, err := json.Marshal(chatRequest{
		Model:     modelName,
		Messages:  messages,
		Tools:     toolSpecs,
		Stream:    true,
		Think:     think,
		Format:    format,
		Options:   opts,
		KeepAlive: c.keepAlive,
	})
	if err != nil {
		return ChatMessage{}, fmt.Errorf("ollama: marshal chat stream: %w", err)
	}

	fullURL, err := url.JoinPath(c.baseURL, "/api/chat")
	if err != nil {
		return ChatMessage{}, fmt.Errorf("ollama: build URL /api/chat: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(payload))
	if err != nil {
		return ChatMessage{}, fmt.Errorf("ollama: build request /api/chat: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ChatMessage{}, ctx.Err()
		}
		return ChatMessage{}, fmt.Errorf("ollama: POST /api/chat: %w", err)
	}
	// Close only, no drain: closing mid-stream is what aborts generation.
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(apiErr); err != nil || apiErr.Message == "" {
			return ChatMessage{}, fmt.Errorf("ollama: POST /api/chat returned status %d", resp.StatusCode)
		}
		return ChatMessage{}, apiErr
	}

	var content, thinking strings.Builder
	var toolCalls []tools.ToolCall

	dec := json.NewDecoder(resp.Body) // no line-length limit, unlike bufio.Scanner
	for {
		var chunk chatResponse
		if err := dec.Decode(&chunk); err != nil {
			if ctx.Err() != nil {
				return ChatMessage{}, ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return ChatMessage{}, fmt.Errorf("ollama: chat stream ended early: %w", io.ErrUnexpectedEOF)
			}
			return ChatMessage{}, fmt.Errorf("ollama: decode chat stream: %w", err)
		}

		if chunk.Error != "" {
			return ChatMessage{}, &APIError{StatusCode: http.StatusOK, Message: chunk.Error}
		}

		if d := chunk.Message.Content; d != "" {
			content.WriteString(d)
			if h.OnContent != nil {
				h.OnContent(d)
			}
		}
		if d := chunk.Message.Thinking; d != "" {
			thinking.WriteString(d)
			if h.OnThinking != nil {
				h.OnThinking(d)
			}
		}
		if len(chunk.Message.ToolCalls) > 0 {
			toolCalls = append(toolCalls, chunk.Message.ToolCalls...)
		}

		if chunk.Done {
			return ChatMessage{
				Role:      "assistant",
				Content:   content.String(),
				Thinking:  thinking.String(),
				ToolCalls: toolCalls,
			}, nil
		}
	}
}
