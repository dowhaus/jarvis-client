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
)

type stubClient struct {
	fn func(ctx context.Context, messages []client.Message) (client.Reply, error)
}

func (s stubClient) Chat(ctx context.Context, messages []client.Message) (client.Reply, error) {
	return s.fn(ctx, messages)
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
	c := stubClient{fn: func(_ context.Context, messages []client.Message) (client.Reply, error) {
		gotMessages = messages
		return client.Reply{Content: "42", ReasoningContent: "math"}, nil
	}}

	var out bytes.Buffer
	if err := chat.RunOneShot(context.Background(), c, "be brief", "answer?", &out, true); err != nil {
		t.Fatalf("RunOneShot failed: %v", err)
	}
	if len(gotMessages) != 2 || gotMessages[0].Role != "system" || gotMessages[1].Content != "answer?" {
		t.Fatalf("unexpected messages: %+v", gotMessages)
	}
	if !strings.Contains(out.String(), "[thinking]\nmath\n[/thinking]\n42\n") {
		t.Fatalf("unexpected output: %q", out.String())
	}

	errClient := stubClient{fn: func(context.Context, []client.Message) (client.Reply, error) {
		return client.Reply{}, errors.New("api down")
	}}
	if err := chat.RunOneShot(context.Background(), errClient, "", "hi", io.Discard, false); err == nil {
		t.Fatal("expected error from failing client")
	}

	if err := chat.RunOneShot(context.Background(), c, "", "hi", &failWriter{failAfter: 0}, true); err == nil {
		t.Fatal("expected write error for thinking output")
	}
}

func TestRunREPL(t *testing.T) {
	calls := 0
	var lastLen int
	c := stubClient{fn: func(_ context.Context, messages []client.Message) (client.Reply, error) {
		calls++
		lastLen = len(messages)
		if calls == 2 {
			return client.Reply{}, errors.New("transient error")
		}
		return client.Reply{Content: "ok"}, nil
	}}

	input := strings.NewReader("\nhello\nfail once\n/clear\nafter clear\n/quit\n")
	var out bytes.Buffer
	if err := chat.RunREPL(context.Background(), c, "sys", input, &out, false); err != nil {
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
	if err := chat.RunREPL(context.Background(), c, "", strings.NewReader("hi\n"), &out, false); err != nil {
		t.Fatalf("RunREPL EOF failed: %v", err)
	}

	// Scanner error path
	if err := chat.RunREPL(context.Background(), c, "", errReader{}, io.Discard, false); err == nil {
		t.Fatal("expected scanner error")
	}

	// Write error paths (banner, prompt, /clear, error line, reply)
	for _, failAfter := range []int{0, 1} {
		if err := chat.RunREPL(context.Background(), c, "", strings.NewReader("hi\n"), &failWriter{failAfter: failAfter}, false); err == nil {
			t.Fatalf("expected write error with failAfter=%d", failAfter)
		}
	}
	if err := chat.RunREPL(context.Background(), c, "", strings.NewReader("/clear\n"), &failWriter{failAfter: 2}, false); err == nil {
		t.Fatal("expected write error on /clear")
	}
	errC := stubClient{fn: func(context.Context, []client.Message) (client.Reply, error) {
		return client.Reply{}, errors.New("boom")
	}}
	if err := chat.RunREPL(context.Background(), errC, "", strings.NewReader("hi\n"), &failWriter{failAfter: 2}, false); err == nil {
		t.Fatal("expected write error on chat error output")
	}
	if err := chat.RunREPL(context.Background(), c, "", strings.NewReader("hi\n"), &failWriter{failAfter: 2}, false); err == nil {
		t.Fatal("expected write error on reply output")
	}
}
