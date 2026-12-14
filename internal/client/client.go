// Package client provides an OpenAI-compatible chat completions client.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// HTTPDoer executes HTTP requests.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// ToolDefinition describes an OpenAI-compatible function tool.
type ToolDefinition struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction describes a callable tool's name, purpose, and JSON schema.
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolCall represents a tool invocation requested by the model.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction holds the invoked function name and JSON-encoded arguments.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Message represents a single chat turn or tool result.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// Reply holds the assistant's response, optional reasoning, and tool calls.
type Reply struct {
	Content          string
	ReasoningContent string
	ToolCalls        []ToolCall
}

// Client sends chat completion requests.
type Client interface {
	Chat(ctx context.Context, messages []Message, tools ...ToolDefinition) (Reply, error)
}

// Option configures a Client.
type Option func(*chatClient)

// WithHTTPClient overrides the default HTTP client.
func WithHTTPClient(doer HTTPDoer) Option {
	return func(c *chatClient) {
		if doer != nil {
			c.httpClient = doer
		}
	}
}

// WithMarshaler overrides the JSON marshaler used for request payloads.
func WithMarshaler(fn func(any) ([]byte, error)) Option {
	return func(c *chatClient) {
		if fn != nil {
			c.marshal = fn
		}
	}
}

type chatClient struct {
	endpoint   string
	apiKey     string
	model      string
	httpClient HTTPDoer
	marshal    func(any) ([]byte, error)
}

type chatRequest struct {
	Model    string           `json:"model"`
	Messages []Message        `json:"messages"`
	Tools    []ToolDefinition `json:"tools,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content          string     `json:"content"`
			ReasoningContent string     `json:"reasoning_content"`
			ToolCalls        []ToolCall `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// New constructs a Client targeting baseURL with the given API key and model.
func New(baseURL, apiKey, model string, opts ...Option) (Client, error) {
	trimmedURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedURL == "" {
		return nil, errors.New("client: baseURL is required")
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("client: apiKey is required")
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("client: model is required")
	}

	c := &chatClient{
		endpoint: trimmedURL + "/chat/completions",
		apiKey:   apiKey,
		model:    model,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
		marshal: json.Marshal,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

func (c *chatClient) Chat(ctx context.Context, messages []Message, tools ...ToolDefinition) (Reply, error) {
	if len(messages) == 0 {
		return Reply{}, errors.New("client: messages must not be empty")
	}

	body, err := c.marshal(chatRequest{
		Model:    c.model,
		Messages: messages,
		Tools:    tools,
	})
	if err != nil {
		return Reply{}, fmt.Errorf("marshal chat request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Reply{}, fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Reply{}, fmt.Errorf("chat request failed: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Debug("close chat response body", "err", closeErr)
		}
	}()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return Reply{}, fmt.Errorf("read chat response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		return Reply{}, fmt.Errorf("chat request returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Reply{}, fmt.Errorf("decode chat response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return Reply{}, fmt.Errorf("chat API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Reply{}, errors.New("chat response contained no choices")
	}

	msg := parsed.Choices[0].Message
	return Reply{
		Content:          msg.Content,
		ReasoningContent: msg.ReasoningContent,
		ToolCalls:        msg.ToolCalls,
	}, nil
}
