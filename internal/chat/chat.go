// Package chat implements one-shot and interactive REPL chat loops.
package chat

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/dowhaus/jarvis-client/internal/client"
)

// RunOneShot sends a single prompt and writes the assistant reply to out.
func RunOneShot(ctx context.Context, c client.Client, systemPrompt, prompt string, out io.Writer, showThinking bool) error {
	messages := initialMessages(systemPrompt)
	messages = append(messages, client.Message{Role: "user", Content: prompt})

	reply, err := c.Chat(ctx, messages)
	if err != nil {
		return err
	}
	return writeReply(out, "", reply, showThinking)
}

// RunREPL runs an interactive multi-turn chat loop reading lines from in and
// writing responses to out. Commands /clear, /exit, and /quit are built in.
func RunREPL(ctx context.Context, c client.Client, systemPrompt string, in io.Reader, out io.Writer, showThinking bool) error {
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

		next := append(messages, client.Message{Role: "user", Content: line})
		reply, err := c.Chat(ctx, next)
		if err != nil {
			if _, writeErr := fmt.Fprintf(out, "error: %v\n", err); writeErr != nil {
				return writeErr
			}
			continue
		}

		messages = append(next, client.Message{Role: "assistant", Content: reply.Content})
		if err := writeReply(out, "jarvis> ", reply, showThinking); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	_, err := fmt.Fprintln(out)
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
