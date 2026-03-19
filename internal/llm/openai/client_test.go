package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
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

func TestCreateShowsHelpfulMissingAPIKeyHint(t *testing.T) {
	client := NewClient("https://example.test/v1", "", "test-model", time.Second)

	_, err := client.Create(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "hello"}},
	})
	if err == nil {
		t.Fatal("expected missing api key error")
	}
	if !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Fatalf("expected default env hint, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "-api-key") {
		t.Fatalf("expected flag hint, got %q", err.Error())
	}
}

func TestCreateShowsProfileAwareMissingAPIKeyHint(t *testing.T) {
	client := NewClient("https://example.test/v1", "", "test-model", time.Second)
	client.SetAPIKeyEnv("ARK_CODE_API_KEY")

	_, err := client.Create(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "hello"}},
	})
	if err == nil {
		t.Fatal("expected missing api key error")
	}
	if !strings.Contains(err.Error(), "ARK_CODE_API_KEY") {
		t.Fatalf("expected custom env hint, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Fatalf("expected fallback env hint, got %q", err.Error())
	}
}

func TestCreateNormalizesToolArgumentsWithLiteralNewlines(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"choices":[{
					"message":{
						"role":"assistant",
						"tool_calls":[{
							"id":"call_1",
							"type":"function",
							"function":{
								"name":"apply_patch",
								"arguments":"{\"patch\":\"*** Begin Patch\n*** Add File: hello.txt\n+hello\n*** End Patch\"}"
							}
						}]
					}
				}]
			}`)),
		}, nil
	})

	resp, err := client.Create(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "make file"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("unexpected tool call count: %d", len(resp.ToolCalls))
	}

	var args struct {
		Patch string `json:"patch"`
	}
	if err := json.Unmarshal(resp.ToolCalls[0].Arguments, &args); err != nil {
		t.Fatalf("expected normalized json args, got err=%v args=%q", err, string(resp.ToolCalls[0].Arguments))
	}
	if !strings.Contains(args.Patch, "*** Add File: hello.txt") {
		t.Fatalf("unexpected patch: %q", args.Patch)
	}
}

func TestCreateStreamParsesContentAndUsage(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(strings.Join([]string{
				`data: {"choices":[{"delta":{"role":"assistant","content":"hel"}}]}`,
				``,
				`data: {"choices":[{"delta":{"content":"lo"}}]}`,
				``,
				`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}}`,
				``,
				`data: [DONE]`,
				``,
			}, "\n"))),
		}, nil
	})

	var chunks []string
	resp, err := client.CreateStream(context.Background(), llm.Request{
		Messages: []llm.Message{
			{Role: "user", Content: "hello"},
		},
	}, func(chunk llm.StreamChunk) error {
		chunks = append(chunks, chunk.Content)
		return nil
	})
	if err != nil {
		t.Fatalf("create stream: %v", err)
	}
	if resp.Content != "hello" {
		t.Fatalf("unexpected content: %q", resp.Content)
	}
	if got := strings.Join(chunks, ""); got != "hello" {
		t.Fatalf("unexpected chunks: %q", got)
	}
	if resp.Usage.TotalTokens != 17 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestCreateStreamParsesToolCalls(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(strings.Join([]string{
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\""}}]}}]}`,
				``,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"README.md\"}"}}]},"finish_reason":"tool_calls"}]}`,
				``,
				`data: [DONE]`,
				``,
			}, "\n"))),
		}, nil
	})

	resp, err := client.CreateStream(context.Background(), llm.Request{
		Messages: []llm.Message{
			{Role: "user", Content: "inspect"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("create stream: %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("unexpected tool call count: %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Name != "read_file" {
		t.Fatalf("unexpected tool name: %+v", resp.ToolCalls[0])
	}
	if got := string(resp.ToolCalls[0].Arguments); got != `{"path":"README.md"}` {
		t.Fatalf("unexpected tool args: %q", got)
	}
}

func TestCreateStreamReturnsOnStopFinishReasonWithoutDone(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	reader := newBlockingStreamReader(strings.Join([]string{
		`data: {"choices":[{"delta":{"role":"assistant","content":"hel"}}]}`,
		``,
		`data: {"choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}}`,
		``,
		``,
	}, "\n"))
	defer reader.Release()

	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(reader),
		}, nil
	})

	type result struct {
		resp llm.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := client.CreateStream(context.Background(), llm.Request{
			Messages: []llm.Message{{Role: "user", Content: "hello"}},
		}, nil)
		done <- result{resp: resp, err: err}
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("create stream: %v", got.err)
		}
		if got.resp.Content != "hello" {
			t.Fatalf("unexpected content: %q", got.resp.Content)
		}
		if got.resp.Usage.TotalTokens != 17 {
			t.Fatalf("unexpected usage: %+v", got.resp.Usage)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("CreateStream did not return after finish_reason")
	}
}

func TestCreateStreamReturnsOnToolCallFinishReasonWithoutDone(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	reader := newBlockingStreamReader(strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\""}}]}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"README.md\"}"}}]},"finish_reason":"tool_calls"}]}`,
		``,
		``,
	}, "\n"))
	defer reader.Release()

	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(reader),
		}, nil
	})

	type result struct {
		resp llm.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := client.CreateStream(context.Background(), llm.Request{
			Messages: []llm.Message{{Role: "user", Content: "inspect"}},
		}, nil)
		done <- result{resp: resp, err: err}
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("create stream: %v", got.err)
		}
		if len(got.resp.ToolCalls) != 1 {
			t.Fatalf("unexpected tool call count: %d", len(got.resp.ToolCalls))
		}
		if got.resp.ToolCalls[0].Name != "read_file" {
			t.Fatalf("unexpected tool name: %+v", got.resp.ToolCalls[0])
		}
		if got := string(got.resp.ToolCalls[0].Arguments); got != `{"path":"README.md"}` {
			t.Fatalf("unexpected tool args: %q", got)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("CreateStream did not return after tool_calls finish_reason")
	}
}

func TestCreateStreamFallsBackToCreateWhenStreamNeverStarts(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", time.Second)
	client.streamStartTimeout = 40 * time.Millisecond

	var mu sync.Mutex
	var requestKinds []string
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		var payload chatRequest
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		if payload.Stream {
			mu.Lock()
			requestKinds = append(requestKinds, "stream")
			mu.Unlock()
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		mu.Lock()
		requestKinds = append(requestKinds, "create")
		mu.Unlock()
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"choices":[{"message":{"role":"assistant","content":"done"}}],
				"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}
			}`)),
		}, nil
	})

	resp, err := client.CreateStream(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "hello"}},
	}, nil)
	if err != nil {
		t.Fatalf("create stream with fallback: %v", err)
	}
	if resp.Content != "done" {
		t.Fatalf("unexpected fallback content: %q", resp.Content)
	}
	mu.Lock()
	if got := strings.Join(requestKinds, ","); got != "stream,create" {
		mu.Unlock()
		t.Fatalf("expected stream fallback order, got %q", got)
	}
	mu.Unlock()
}

func TestCreateStreamReturnsFriendlyTimeoutError(t *testing.T) {
	client := NewClient("https://example.test/v1", "test-key", "test-model", 2*time.Second)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(timeoutReader{
				read: func(p []byte) (int, error) {
					return 0, context.DeadlineExceeded
				},
			}),
		}, nil
	})

	_, err := client.CreateStream(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "hello"}},
	}, nil)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(err.Error(), "model response timed out after 2s") {
		t.Fatalf("expected friendly timeout message, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "Client.Timeout") {
		t.Fatalf("expected raw Go timeout to be hidden, got %q", err.Error())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type timeoutReader struct {
	read func([]byte) (int, error)
}

func (r timeoutReader) Read(p []byte) (int, error) {
	if r.read != nil {
		return r.read(p)
	}
	return 0, errors.New("unexpected read")
}

type blockingStreamReader struct {
	mu      sync.Mutex
	data    []byte
	offset  int
	release chan struct{}
}

func newBlockingStreamReader(data string) *blockingStreamReader {
	return &blockingStreamReader{
		data:    []byte(data),
		release: make(chan struct{}),
	}
}

func (r *blockingStreamReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	if r.offset < len(r.data) {
		n := copy(p, r.data[r.offset:])
		r.offset += n
		r.mu.Unlock()
		return n, nil
	}
	release := r.release
	r.mu.Unlock()

	<-release
	return 0, io.EOF
}

func (r *blockingStreamReader) Release() {
	r.mu.Lock()
	release := r.release
	r.release = nil
	r.mu.Unlock()

	if release != nil {
		close(release)
	}
}
