// Package chat implements one-shot and interactive REPL chat loops.
package chat

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

const maxToolRounds = 5

// ToolHandler executes or dry-runs a model-requested tool call, returning a
// human-readable summary for terminal display and a JSON string for the model.
type ToolHandler func(ctx context.Context, call client.ToolCall) (display string, result string)

// RunOneShot sends a single prompt and writes simulated actions and the reply to out.
func RunOneShot(ctx context.Context, c client.Client, systemPrompt, prompt string, tools []client.ToolDefinition, out io.Writer, showThinking bool, onTool ToolHandler) error {
	messages := initialMessages(systemPrompt)
	messages = append(messages, client.Message{Role: "user", Content: prompt})

	_, err := completeTurn(ctx, c, messages, tools, "", out, showThinking, onTool)
	return err
}

// RunREPL runs an interactive multi-turn chat loop reading lines from in and
// writing simulated actions and responses to out. Commands /clear, /exit, and /quit are built in.
func RunREPL(ctx context.Context, c client.Client, systemPrompt string, tools []client.ToolDefinition, in io.Reader, out io.Writer, showThinking bool, onTool ToolHandler) error {
	messages := initialMessages(systemPrompt)
	scanner := bufio.NewScanner(in)

	if _, err := fmt.Fprintln(out, "Jarvis chat ready (/clear to reset, /quit to exit)"); err != nil {
		return err
	}

	for {
		if _, err := fmt.Fprint(out, "\nyou> "); err != nil {
			return err
		}
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch line {
		case "/exit", "/quit":
			return nil
		case "/clear":
			messages = initialMessages(systemPrompt)
			if _, err := fmt.Fprintln(out, "Cleared conversation."); err != nil {
				return err
			}
			continue
		}

		next := make([]client.Message, len(messages)+1)
		copy(next, messages)
		next[len(messages)] = client.Message{Role: "user", Content: line}
		updated, err := completeTurn(ctx, c, next, tools, "jarvis> ", out, showThinking, onTool)
		if err != nil {
			if _, writeErr := fmt.Fprintf(out, "error: %v\n", err); writeErr != nil {
				return writeErr
			}
			continue
		}
		messages = updated
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	_, err := fmt.Fprintln(out)
	return err
}

func completeTurn(ctx context.Context, c client.Client, messages []client.Message, tools []client.ToolDefinition, prefix string, out io.Writer, showThinking bool, onTool ToolHandler) ([]client.Message, error) {
	for range maxToolRounds {
		reply, err := c.Chat(ctx, messages, tools...)
		if err != nil {
			return nil, err
		}
		if len(reply.ToolCalls) == 0 {
			if err := writeReply(out, prefix, reply, showThinking); err != nil {
				return nil, err
			}
			return append(messages, client.Message{Role: "assistant", Content: reply.Content}), nil
		}

		messages = append(messages, client.Message{
			Role:      "assistant",
			Content:   reply.Content,
			ToolCalls: reply.ToolCalls,
		})
		for _, tc := range reply.ToolCalls {
			var action, result string
			if onTool != nil {
				action, result = onTool(ctx, tc)
			} else {
				action, result = ha.Simulate(tc)
			}
			if _, err := fmt.Fprintln(out, action); err != nil {
				return nil, err
			}
			messages = append(messages, client.Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    result,
			})
		}
	}
	return nil, errors.New("exceeded maximum tool call rounds")
}

func initialMessages(systemPrompt string) []client.Message {
	if strings.TrimSpace(systemPrompt) == "" {
		return nil
	}
	return []client.Message{{Role: "system", Content: systemPrompt}}
}

func writeReply(out io.Writer, prefix string, reply client.Reply, showThinking bool) error {
	if showThinking && strings.TrimSpace(reply.ReasoningContent) != "" {
		if _, err := fmt.Fprintf(out, "[thinking]\n%s\n[/thinking]\n", strings.TrimSpace(reply.ReasoningContent)); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "%s%s\n", prefix, strings.TrimSpace(reply.Content))
	return err
}
