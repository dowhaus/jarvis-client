package chat_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/dowhaus/jarvis-client/internal/chat"
	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

type stubClient struct {
	fn func(ctx context.Context, messages []client.Message, tools ...client.ToolDefinition) (client.Reply, error)
}

func (s stubClient) Chat(ctx context.Context, messages []client.Message, tools ...client.ToolDefinition) (client.Reply, error) {
	return s.fn(ctx, messages, tools...)
}

type failWriter struct {
	failAfter int
	writes    int
}

func (w *failWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > w.failAfter {
		return 0, errors.New("write error")
	}
	return len(p), nil
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("scan error") }

func TestRunOneShot(t *testing.T) {
	var gotMessages []client.Message
	c := stubClient{fn: func(_ context.Context, messages []client.Message, _ ...client.ToolDefinition) (client.Reply, error) {
		gotMessages = messages
		return client.Reply{Content: "42", ReasoningContent: "math"}, nil
	}}

	var out bytes.Buffer
	if err := chat.RunOneShot(context.Background(), c, "be brief", "answer?", nil, &out, true, nil); err != nil {
		t.Fatalf("RunOneShot failed: %v", err)
	}
	if len(gotMessages) != 2 || gotMessages[0].Role != "system" || gotMessages[1].Content != "answer?" {
		t.Fatalf("unexpected messages: %+v", gotMessages)
	}
	if !strings.Contains(out.String(), "[thinking]\nmath\n[/thinking]\n42\n") {
		t.Fatalf("unexpected output: %q", out.String())
	}

	errClient := stubClient{fn: func(context.Context, []client.Message, ...client.ToolDefinition) (client.Reply, error) {
		return client.Reply{}, errors.New("api down")
	}}
	if err := chat.RunOneShot(context.Background(), errClient, "", "hi", nil, io.Discard, false, nil); err == nil {
		t.Fatal("expected error from failing client")
	}

	if err := chat.RunOneShot(context.Background(), c, "", "hi", nil, &failWriter{failAfter: 0}, true, nil); err == nil {
		t.Fatal("expected write error for thinking output")
	}
}

func TestRunOneShotWithTools(t *testing.T) {
	calls := 0
	c := stubClient{fn: func(_ context.Context, messages []client.Message, _ ...client.ToolDefinition) (client.Reply, error) {
		calls++
		if calls == 1 {
			return client.Reply{
				ToolCalls: []client.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: client.ToolCallFunction{
						Name:      "HassTurnOn",
						Arguments: `{"name":"kitchen light"}`,
					},
				}},
			}, nil
		}
		if len(messages) != 4 || messages[3].Role != "tool" || messages[3].ToolCallID != "call_1" {
			t.Fatalf("unexpected tool follow-up messages: %+v", messages)
		}
		return client.Reply{Content: "Turned on the kitchen light."}, nil
	}}

	var out bytes.Buffer
	if err := chat.RunOneShot(context.Background(), c, "sys", "turn on kitchen light", ha.Tools(), &out, false, nil); err != nil {
		t.Fatalf("RunOneShot with tools failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "would turn on kitchen light\nTurned on the kitchen light.\n") {
		t.Fatalf("unexpected output: %q", got)
	}

	// Custom ToolHandler
	calls = 0
	out.Reset()
	customHandler := func(_ context.Context, call client.ToolCall) (string, string) {
		return "[custom] would call " + call.Function.Name, `{"success":true}`
	}
	if err := chat.RunOneShot(context.Background(), c, "sys", "turn on kitchen light", ha.Tools(), &out, false, customHandler); err != nil {
		t.Fatalf("RunOneShot with custom handler failed: %v", err)
	}
	if !strings.Contains(out.String(), "[custom] would call HassTurnOn") {
		t.Fatalf("unexpected custom handler output: %q", out.String())
	}

	// Write error while printing simulated action
	calls = 0
	if err := chat.RunOneShot(context.Background(), c, "sys", "turn on kitchen light", ha.Tools(), &failWriter{failAfter: 0}, false, nil); err == nil {
		t.Fatal("expected write error on action output")
	}

	// Exceeded max tool rounds
	loopClient := stubClient{fn: func(context.Context, []client.Message, ...client.ToolDefinition) (client.Reply, error) {
		return client.Reply{
			ToolCalls: []client.ToolCall{{
				ID:       "loop",
				Type:     "function",
				Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: `{"name":"lamp"}`},
			}},
		}, nil
	}}
	if err := chat.RunOneShot(context.Background(), loopClient, "", "loop", ha.Tools(), io.Discard, false, nil); err == nil {
		t.Fatal("expected max tool rounds error")
	}
}

func TestRunREPL(t *testing.T) {
	calls := 0
	var lastLen int
	c := stubClient{fn: func(_ context.Context, messages []client.Message, _ ...client.ToolDefinition) (client.Reply, error) {
		calls++
		lastLen = len(messages)
		if calls == 2 {
			return client.Reply{}, errors.New("transient error")
		}
		return client.Reply{Content: "ok"}, nil
	}}

	input := strings.NewReader("\nhello\nfail once\n/clear\nafter clear\n/quit\n")
	var out bytes.Buffer
	if err := chat.RunREPL(context.Background(), c, "sys", nil, input, &out, false, nil); err != nil {
		t.Fatalf("RunREPL failed: %v", err)
	}
	if calls != 3 || lastLen != 2 {
		t.Fatalf("calls=%d lastLen=%d, want calls=3 lastLen=2", calls, lastLen)
	}
	got := out.String()
	if !strings.Contains(got, "error: transient error") || !strings.Contains(got, "Cleared conversation.") || !strings.Contains(got, "jarvis> ok") {
		t.Fatalf("unexpected REPL output: %q", got)
	}

	// EOF path
	out.Reset()
	if err := chat.RunREPL(context.Background(), c, "", nil, strings.NewReader("hi\n"), &out, false, nil); err != nil {
		t.Fatalf("RunREPL EOF failed: %v", err)
	}

	// Scanner error path
	if err := chat.RunREPL(context.Background(), c, "", nil, errReader{}, io.Discard, false, nil); err == nil {
		t.Fatal("expected scanner error")
	}

	// Write error paths (banner, prompt, /clear, error line, reply)
	for _, failAfter := range []int{0, 1} {
		if err := chat.RunREPL(context.Background(), c, "", nil, strings.NewReader("hi\n"), &failWriter{failAfter: failAfter}, false, nil); err == nil {
			t.Fatalf("expected write error with failAfter=%d", failAfter)
		}
	}
	if err := chat.RunREPL(context.Background(), c, "", nil, strings.NewReader("/clear\n"), &failWriter{failAfter: 2}, false, nil); err == nil {
		t.Fatal("expected write error on /clear")
	}
	errC := stubClient{fn: func(context.Context, []client.Message, ...client.ToolDefinition) (client.Reply, error) {
		return client.Reply{}, errors.New("boom")
	}}
	if err := chat.RunREPL(context.Background(), errC, "", nil, strings.NewReader("hi\n"), &failWriter{failAfter: 2}, false, nil); err == nil {
		t.Fatal("expected write error on chat error output")
	}
	if err := chat.RunREPL(context.Background(), c, "", nil, strings.NewReader("hi\n"), &failWriter{failAfter: 2}, false, nil); err == nil {
		t.Fatal("expected write error on reply output")
	}
}
