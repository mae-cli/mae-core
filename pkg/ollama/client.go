package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

type APIError struct {
	StatusCode int    `json:"-"`
	Message    string `json:"error"`
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("ollama: status %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("ollama: status %d", e.StatusCode)
}

type Client struct {
	baseURL   string
	http      *http.Client
	numCtx    int // 0 = package default (defaultNumCtx)
	keepAlive any // nil = omit (server default); "-1" string becomes -1 (forever)
}

func NewClient() *Client {
	return &Client{
		baseURL: OllamaEndpoint,
		http:    &http.Client{},
	}
}

// SetNumCtx overrides the default context window sent with chat/generate
// requests (0 or negative keeps the default).
func (c *Client) SetNumCtx(n int) {
	if n > 0 {
		c.numCtx = n
	}
}

// SetKeepAlive sets the keep_alive sent with every request, so a warmed model
// is not reset to the server default on the first chat call. "-1" means keep
// forever; empty keeps the server default (omit the field).
func (c *Client) SetKeepAlive(v string) {
	switch v {
	case "":
		c.keepAlive = nil
	case "-1":
		c.keepAlive = -1
	default:
		c.keepAlive = v
	}
}

func (c *Client) numCtxOrDefault() int {
	if c.numCtx > 0 {
		return c.numCtx
	}
	return defaultNumCtx
}

// ── HTTP Helpers ──────────────────────────────────────────────────────────────

func get[Resp any](c *Client, ctx context.Context, path string) (*Resp, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	fullURL, err := url.JoinPath(c.baseURL, path)
	if err != nil {
		return nil, fmt.Errorf("ollama: build URL %s: %w", path, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ollama: build request %s: %w", path, err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: GET %s: %w", path, err)
	}
	defer func() {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		if err := json.NewDecoder(resp.Body).Decode(apiErr); err != nil || apiErr.Message == "" {
			return nil, fmt.Errorf("ollama: GET %s returned status %d", path, resp.StatusCode)
		}
		return nil, apiErr
	}

	var out Resp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("ollama: decode GET %s: %w", path, err)
	}

	return &out, nil
}

func post[Req, Resp any](c *Client, ctx context.Context, path string, body Req) (*Resp, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("ollama: marshal payload %s: %w", path, err)
	}

	fullURL, err := url.JoinPath(c.baseURL, path)
	if err != nil {
		return nil, fmt.Errorf("ollama: build URL %s: %w", path, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("ollama: build request %s: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: POST %s: %w", path, err)
	}
	defer func() {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		if err := json.NewDecoder(resp.Body).Decode(apiErr); err != nil || apiErr.Message == "" {
			return nil, fmt.Errorf("ollama: POST %s returned status %d", path, resp.StatusCode)
		}
		return nil, apiErr
	}

	var out Resp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("ollama: decode POST %s: %w", path, err)
	}

	return &out, nil
}
