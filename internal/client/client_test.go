package client_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dowhaus/jarvis-client/internal/client"
)

type stubDoer struct {
	fn func(req *http.Request) (*http.Response, error)
}

func (s stubDoer) Do(req *http.Request) (*http.Response, error) {
	return s.fn(req)
}

type errReaderCloser struct{}

func (errReaderCloser) Read([]byte) (int, error) { return 0, errors.New("read boom") }
func (errReaderCloser) Close() error             { return errors.New("close boom") }

func TestNewValidation(t *testing.T) {
	if _, err := client.New("", "k", "m"); err == nil {
		t.Fatal("expected error for empty baseURL")
	}
	if _, err := client.New("https://x", "", "m"); err == nil {
		t.Fatal("expected error for empty apiKey")
	}
	if _, err := client.New("https://x", "k", ""); err == nil {
		t.Fatal("expected error for empty model")
	}
}

func TestChatSuccess(t *testing.T) {
	var gotAuth, gotURL string
	c, err := client.New("https://llm.example.com/v1/", "secret", "jarvis", client.WithHTTPClient(stubDoer{
		fn: func(req *http.Request) (*http.Response, error) {
			gotAuth = req.Header.Get("Authorization")
			gotURL = req.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"hello","reasoning_content":"thought"}}]}`)),
			}, nil
		},
	}))
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	reply, err := c.Chat(context.Background(), []client.Message{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatalf("Chat failed: %v", err)
	}
	if gotAuth != "Bearer secret" || gotURL != "https://llm.example.com/v1/chat/completions" {
		t.Fatalf("unexpected request: auth=%q url=%q", gotAuth, gotURL)
	}
	if reply.Content != "hello" || reply.ReasoningContent != "thought" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
}

func TestChatErrors(t *testing.T) {
	c, err := client.New("https://llm.example.com/v1", "secret", "jarvis", client.WithHTTPClient(stubDoer{
		fn: func(*http.Request) (*http.Response, error) {
			return nil, errors.New("network down")
		},
	}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.Chat(context.Background(), nil); err == nil {
		t.Fatal("expected error for empty messages")
	}
	if _, err := c.Chat(context.Background(), []client.Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatal("expected error for failed HTTP call")
	}

	marshalErrClient, err := client.New("https://llm.example.com/v1", "secret", "jarvis", client.WithMarshaler(func(any) ([]byte, error) {
		return nil, errors.New("marshal boom")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := marshalErrClient.Chat(context.Background(), []client.Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatal("expected error for marshal failure")
	}

	// Invalid URL to trigger http.NewRequestWithContext failure.
	badURLClient, err := client.New("://bad-url", "secret", "jarvis")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := badURLClient.Chat(context.Background(), []client.Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatal("expected error for invalid URL")
	}

	cases := []struct {
		name string
		resp *http.Response
	}{
		{
			name: "body read and close error",
			resp: &http.Response{StatusCode: http.StatusOK, Body: errReaderCloser{}},
		},
		{
			name: "http 500",
			resp: &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("boom"))},
		},
		{
			name: "invalid json",
			resp: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{"))},
		},
		{
			name: "api error field",
			resp: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"bad model"}}`))},
		},
		{
			name: "no choices",
			resp: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[]}`))},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cl, err := client.New("https://llm.example.com/v1", "secret", "jarvis", client.WithHTTPClient(stubDoer{
				fn: func(*http.Request) (*http.Response, error) { return tc.resp, nil },
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cl.Chat(context.Background(), []client.Message{{Role: "user", Content: "hi"}}); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
