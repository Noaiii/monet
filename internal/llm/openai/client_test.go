package openai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"monet/internal/llm"
)

func TestCreateParsesUsage(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
			"choices":[{"message":{"role":"assistant","content":"done"}}],
			"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}
		}`)),
		}, nil
	})

	resp, err := client.Create(context.Background(), llm.Request{
		SystemPrompt: "system",
		Messages: []llm.Message{
			{Role: "user", Content: "hello"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if resp.Content != "done" {
		t.Fatalf("unexpected content: %q", resp.Content)
	}
	if resp.Usage.InputTokens != 12 || resp.Usage.OutputTokens != 5 || resp.Usage.TotalTokens != 17 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestCreateAllowsMissingUsage(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)),
		}, nil
	})

	resp, err := client.Create(context.Background(), llm.Request{
		Messages: []llm.Message{
			{Role: "user", Content: "hello"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !resp.Usage.IsZero() {
		t.Fatalf("expected zero usage, got %+v", resp.Usage)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
