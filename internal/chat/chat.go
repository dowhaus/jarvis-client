// Package chat implements one-shot and interactive REPL chat loops.
package chat

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

const maxToolRounds = 5

// ToolHandler executes or dry-runs a model-requested tool call, returning a
// human-readable summary for terminal display and a JSON string for the model.
type ToolHandler func(ctx context.Context, call client.ToolCall) (display string, result string)

// RunOneShot sends a single prompt and writes simulated actions and the reply to out.
func RunOneShot(ctx context.Context, c client.Client, systemPrompt, prompt string, tools []client.ToolDefinition, out io.Writer, showThinking bool, onTool ToolHandler) error {
	start := time.Now()
	messages := initialMessages(systemPrompt)
	messages = append(messages, client.Message{Role: "user", Content: prompt})

	if _, err := completeTurn(ctx, c, messages, tools, "", out, showThinking, onTool); err != nil {
		return err
	}
	return writeElapsed(out, start)
}

// RunHAOneShot sends a single prompt to Home Assistant's conversation API.
func RunHAOneShot(ctx context.Context, hc ha.Client, agentID, prompt string, out io.Writer) error {
	start := time.Now()
	reply, _, err := hc.ProcessConversation(ctx, agentID, "", prompt)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, reply); err != nil {
		return err
	}
	return writeElapsed(out, start)
}

// RunHAREPL runs an interactive multi-turn chat loop against Home Assistant's
// conversation API, preserving conversation_id across turns until /clear.
func RunHAREPL(ctx context.Context, hc ha.Client, agentID string, in io.Reader, out io.Writer) error {
	var conversationID string
	return runREPLLoop(in, out, func() {
		conversationID = ""
	}, func(line string) error {
		reply, nextID, err := hc.ProcessConversation(ctx, agentID, conversationID, line)
		if err != nil {
			return err
		}
		if nextID != "" {
			conversationID = nextID
		}
		_, err = fmt.Fprintf(out, "jarvis> %s\n", reply)
		return err
	})
}

// RunREPL runs an interactive multi-turn chat loop reading lines from in and
// writing simulated actions and responses to out. Commands /clear, /exit, and /quit are built in.
func RunREPL(ctx context.Context, c client.Client, systemPrompt string, tools []client.ToolDefinition, in io.Reader, out io.Writer, showThinking bool, onTool ToolHandler) error {
	messages := initialMessages(systemPrompt)
	return runREPLLoop(in, out, func() {
		messages = initialMessages(systemPrompt)
	}, func(line string) error {
		next := make([]client.Message, len(messages)+1)
		copy(next, messages)
		next[len(messages)] = client.Message{Role: "user", Content: line}
		updated, err := completeTurn(ctx, c, next, tools, "jarvis> ", out, showThinking, onTool)
		if err != nil {
			return err
		}
		messages = updated
		return nil
	})
}

func runREPLLoop(in io.Reader, out io.Writer, onClear func(), onTurn func(line string) error) error {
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
			onClear()
			if _, err := fmt.Fprintln(out, "Cleared conversation."); err != nil {
				return err
			}
			continue
		}

		start := time.Now()
		if err := onTurn(line); err != nil {
			if _, writeErr := fmt.Fprintf(out, "error: %v\n", err); writeErr != nil {
				return writeErr
			}
			continue
		}
		if err := writeElapsed(out, start); err != nil {
			return err
		}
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

func writeElapsed(out io.Writer, start time.Time) error {
	_, err := fmt.Fprintf(out, "[%.2fs]\n", time.Since(start).Seconds())
	return err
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
