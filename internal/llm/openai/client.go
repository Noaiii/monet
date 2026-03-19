package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"monet/internal/llm"
)

type Client struct {
	baseURL        string
	apiKey         string
	apiKeyEnv      string
	model          string
	requestTimeout time.Duration
	// streamStartTimeout bounds how long interactive streaming can wait for the
	// first provider event before falling back to a regular non-stream request.
	// Tests may override it to exercise the fallback deterministically.
	streamStartTimeout time.Duration
	httpClient         *http.Client
}

const defaultRequestTimeout = 5 * time.Minute
const defaultStreamStartTimeout = 45 * time.Second
const defaultAPIKeyEnv = "OPENAI_API_KEY"

func NewClient(baseURL, apiKey, model string, requestTimeout time.Duration) *Client {
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}

	return &Client{
		baseURL:        strings.TrimRight(baseURL, "/"),
		apiKey:         strings.TrimSpace(apiKey),
		apiKeyEnv:      defaultAPIKeyEnv,
		model:          strings.TrimSpace(model),
		requestTimeout: requestTimeout,
		httpClient: &http.Client{
			Timeout: 0,
		},
	}
}

// SetAPIKeyEnv lets the CLI surface a profile-specific env var in request-time
// validation errors without forcing API key validation during startup.
func (c *Client) SetAPIKeyEnv(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		c.apiKeyEnv = defaultAPIKeyEnv
		return
	}
	c.apiKeyEnv = name
}

type chatRequest struct {
	Model         string             `json:"model"`
	Messages      []chatMessage      `json:"messages"`
	Tools         []chatTool         `json:"tools,omitempty"`
	ToolChoice    string             `json:"tool_choice,omitempty"`
	Stream        bool               `json:"stream,omitempty"`
	StreamOptions *chatStreamOptions `json:"stream_options,omitempty"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

type chatFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage,omitempty"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

type chatStreamResponse struct {
	Choices []struct {
		Delta struct {
			Content   string               `json:"content"`
			ToolCalls []chatStreamToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage,omitempty"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

type chatStreamToolCall struct {
	Index    int              `json:"index"`
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

type streamAccumulator struct {
	content   strings.Builder
	usage     llm.Usage
	toolCalls map[int]*toolCallAccumulator
}

type toolCallAccumulator struct {
	id        string
	name      string
	arguments strings.Builder
}

type providerTimeoutError struct {
	stage   string
	timeout time.Duration
}

func (e providerTimeoutError) Error() string {
	timeoutText := formatTimeout(e.timeout)
	switch e.stage {
	case "send_request":
		return fmt.Sprintf("provider request timed out after %s before the model started responding", timeoutText)
	case "read_response":
		return fmt.Sprintf("provider response timed out after %s while reading the response body", timeoutText)
	case "read_stream":
		return fmt.Sprintf("model response timed out after %s while reading the streaming output", timeoutText)
	default:
		return fmt.Sprintf("provider request timed out after %s", timeoutText)
	}
}

func (c *Client) Create(ctx context.Context, req llm.Request) (llm.Response, error) {
	if c.apiKey == "" {
		return llm.Response{}, c.missingAPIKeyError()
	}
	if c.baseURL == "" {
		return llm.Response{}, fmt.Errorf("base URL is empty")
	}
	if c.model == "" {
		return llm.Response{}, fmt.Errorf("model is empty")
	}
	ctx, cancel := c.withRequestTimeout(ctx)
	defer cancel()

	payload := buildChatRequest(c.model, req)

	body, err := json.Marshal(payload)
	if err != nil {
		return llm.Response{}, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return llm.Response{}, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return llm.Response{}, c.wrapRequestError("send_request", "send request", err)
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return llm.Response{}, c.wrapRequestError("read_response", "read response", err)
	}

	if httpResp.StatusCode >= 400 {
		return llm.Response{}, fmt.Errorf("provider error (%s): %s", httpResp.Status, strings.TrimSpace(string(respBody)))
	}

	var resp chatResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return llm.Response{}, fmt.Errorf("decode response: %w", err)
	}
	if resp.Error != nil {
		return llm.Response{}, fmt.Errorf("provider error: %s", resp.Error.Message)
	}
	if len(resp.Choices) == 0 {
		return llm.Response{}, fmt.Errorf("provider returned no choices")
	}

	msg := resp.Choices[0].Message
	out := llm.Response{
		Content:   msg.Content,
		ToolCalls: make([]llm.ToolCall, 0, len(msg.ToolCalls)),
	}
	if resp.Usage != nil {
		out.Usage = llm.Usage{
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
			TotalTokens:  resp.Usage.TotalTokens,
		}
	}

	for _, tc := range msg.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, llm.ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: normalizeToolArguments(tc.Function.Arguments),
		})
	}

	return out, nil
}

func (c *Client) CreateStream(ctx context.Context, req llm.Request, onChunk func(llm.StreamChunk) error) (llm.Response, error) {
	if c.apiKey == "" {
		return llm.Response{}, c.missingAPIKeyError()
	}
	if c.baseURL == "" {
		return llm.Response{}, fmt.Errorf("base URL is empty")
	}
	if c.model == "" {
		return llm.Response{}, fmt.Errorf("model is empty")
	}
	ctx, cancel := c.withRequestTimeout(ctx)
	defer cancel()

	startTimeout := c.effectiveStreamStartTimeout()
	if startTimeout <= 0 {
		return c.createStreamingResponse(ctx, req, onChunk, nil)
	}

	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()

	var signalOnce sync.Once
	streamStarted := make(chan struct{})
	resultCh := make(chan streamResult, 1)
	go func() {
		resp, err := c.createStreamingResponse(streamCtx, req, onChunk, func() {
			signalOnce.Do(func() {
				close(streamStarted)
			})
		})
		resultCh <- streamResult{resp: resp, err: err}
	}()

	timer := time.NewTimer(startTimeout)
	defer timer.Stop()

	for {
		var timerCh <-chan time.Time
		if timer != nil {
			timerCh = timer.C
		}
		select {
		case result := <-resultCh:
			return result.resp, result.err
		case <-streamStarted:
			if timer != nil && !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			result := <-resultCh
			return result.resp, result.err
		case <-timerCh:
			// Some OpenAI-compatible providers keep the streaming request open
			// without sending the first SSE event for a long time. Once the start
			// timeout elapses, cancel that attempt and fall back to a regular
			// request so the interactive UI does not look dead for minutes.
			streamCancel()
			return c.Create(ctx, req)
		}
	}
}

type streamResult struct {
	resp llm.Response
	err  error
}

func (c *Client) effectiveStreamStartTimeout() time.Duration {
	if c.streamStartTimeout > 0 {
		return c.streamStartTimeout
	}
	if c.requestTimeout <= 0 {
		return defaultStreamStartTimeout
	}
	timeout := c.requestTimeout / 3
	switch {
	case timeout < 10*time.Second:
		return 0
	case timeout > defaultStreamStartTimeout:
		return defaultStreamStartTimeout
	default:
		return timeout
	}
}

func (c *Client) createStreamingResponse(ctx context.Context, req llm.Request, onChunk func(llm.StreamChunk) error, onActivity func()) (llm.Response, error) {
	payload := buildChatRequest(c.model, req)
	payload.Stream = true
	payload.StreamOptions = &chatStreamOptions{IncludeUsage: true}

	resp, err := c.sendStreamingRequest(ctx, payload)
	if err != nil {
		return llm.Response{}, err
	}
	defer resp.Body.Close()

	out, err := decodeStreamingResponse(resp.Body, onChunk, onActivity)
	if err != nil {
		return llm.Response{}, c.wrapRequestError("read_stream", "read stream", err)
	}
	return out, nil
}

func buildChatRequest(model string, req llm.Request) chatRequest {
	payload := chatRequest{
		Model:      model,
		Messages:   make([]chatMessage, 0, len(req.Messages)+1),
		Tools:      make([]chatTool, 0, len(req.Tools)),
		ToolChoice: "auto",
	}

	if strings.TrimSpace(req.SystemPrompt) != "" {
		payload.Messages = append(payload.Messages, chatMessage{
			Role:    "system",
			Content: req.SystemPrompt,
		})
	}

	for _, msg := range req.Messages {
		payload.Messages = append(payload.Messages, toChatMessage(msg))
	}

	for _, tool := range req.Tools {
		payload.Tools = append(payload.Tools, chatTool{
			Type: "function",
			Function: chatFunction{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  tool.JSONSchema,
			},
		})
	}
	return payload
}

func (c *Client) sendStreamingRequest(ctx context.Context, payload chatRequest) (*http.Response, error) {
	resp, body, err := c.doRequest(ctx, payload)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 400 {
		return resp, nil
	}
	resp.Body.Close()

	message := strings.TrimSpace(string(body))
	if payload.StreamOptions != nil && looksLikeUnsupportedStreamOptions(message) {
		payload.StreamOptions = nil
		retryResp, _, retryErr := c.doRequest(ctx, payload)
		if retryErr != nil {
			return nil, retryErr
		}
		if retryResp.StatusCode < 400 {
			return retryResp, nil
		}

		retryBody, readErr := io.ReadAll(retryResp.Body)
		retryResp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read response: %w", readErr)
		}
		return nil, fmt.Errorf("provider error (%s): %s", retryResp.Status, strings.TrimSpace(string(retryBody)))
	}

	return nil, fmt.Errorf("provider error (%s): %s", resp.Status, message)
}

func (c *Client) doRequest(ctx context.Context, payload chatRequest) (*http.Response, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, nil, c.wrapRequestError("send_request", "send request", err)
	}
	if httpResp.StatusCode < 400 {
		return httpResp, nil, nil
	}

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		httpResp.Body.Close()
		return nil, nil, c.wrapRequestError("read_response", "read response", err)
	}
	return httpResp, respBody, nil
}

func (c *Client) missingAPIKeyError() error {
	if strings.TrimSpace(c.apiKeyEnv) != "" && c.apiKeyEnv != defaultAPIKeyEnv {
		return fmt.Errorf("API key is not set; set %s, set %s, or pass -api-key", c.apiKeyEnv, defaultAPIKeyEnv)
	}
	return fmt.Errorf("API key is not set; set %s or pass -api-key", defaultAPIKeyEnv)
}

func decodeStreamingResponse(body io.Reader, onChunk func(llm.StreamChunk) error, onActivity func()) (llm.Response, error) {
	reader := bufio.NewReader(body)
	acc := streamAccumulator{
		toolCalls: make(map[int]*toolCallAccumulator),
	}
	var eventLines []string

	for {
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return llm.Response{}, fmt.Errorf("read stream: %w", err)
		}

		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			done, finished, procErr := processStreamEvent(eventLines, &acc, onChunk, onActivity)
			if procErr != nil {
				return llm.Response{}, procErr
			}
			eventLines = nil
			if done || finished {
				return acc.response(), nil
			}
		} else if strings.HasPrefix(trimmed, "data:") {
			eventLines = append(eventLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "data:")))
		}

		if err == io.EOF {
			if len(eventLines) > 0 {
				done, finished, procErr := processStreamEvent(eventLines, &acc, onChunk, onActivity)
				if procErr != nil {
					return llm.Response{}, procErr
				}
				if done || finished {
					return acc.response(), nil
				}
			}
			return acc.response(), nil
		}
	}
}

func (c *Client) withRequestTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.requestTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.requestTimeout)
}

func (c *Client) wrapRequestError(stage, prefix string, err error) error {
	if err == nil {
		return nil
	}
	if isTimeoutError(err) {
		return providerTimeoutError{stage: stage, timeout: c.requestTimeout}
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func formatTimeout(timeout time.Duration) string {
	if timeout <= 0 {
		return "the configured limit"
	}
	if timeout%time.Second == 0 {
		return timeout.String()
	}
	return timeout.Round(time.Millisecond).String()
}

func processStreamEvent(lines []string, acc *streamAccumulator, onChunk func(llm.StreamChunk) error, onActivity func()) (bool, bool, error) {
	if len(lines) == 0 {
		return false, false, nil
	}

	data := strings.Join(lines, "\n")
	if data == "[DONE]" {
		return true, false, nil
	}

	var resp chatStreamResponse
	if err := json.Unmarshal([]byte(data), &resp); err != nil {
		return false, false, fmt.Errorf("decode stream event: %w", err)
	}
	if resp.Error != nil {
		return false, false, fmt.Errorf("provider error: %s", resp.Error.Message)
	}
	if resp.Usage != nil {
		acc.usage = llm.Usage{
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
			TotalTokens:  resp.Usage.TotalTokens,
		}
	}
	if onActivity != nil && (len(resp.Choices) > 0 || resp.Usage != nil) {
		onActivity()
	}

	finished := false
	for _, choice := range resp.Choices {
		if choice.Delta.Content != "" {
			acc.content.WriteString(choice.Delta.Content)
			if onChunk != nil {
				if err := onChunk(llm.StreamChunk{Content: choice.Delta.Content}); err != nil {
					return false, false, err
				}
			}
		}
		for _, toolCall := range choice.Delta.ToolCalls {
			acc.addToolCall(toolCall)
		}
		if strings.TrimSpace(choice.FinishReason) != "" {
			finished = true
		}
	}

	// Some OpenAI-compatible providers emit a final chunk with finish_reason but
	// never send a trailing [DONE] marker or promptly close the connection. Once
	// finish_reason arrives, the model has completed the turn, so prefer a clean
	// return over hanging the interactive loop on provider-specific framing.
	return false, finished, nil
}

func (a *streamAccumulator) addToolCall(call chatStreamToolCall) {
	if a.toolCalls == nil {
		a.toolCalls = make(map[int]*toolCallAccumulator)
	}
	entry, ok := a.toolCalls[call.Index]
	if !ok {
		entry = &toolCallAccumulator{}
		a.toolCalls[call.Index] = entry
	}
	if call.ID != "" {
		entry.id = call.ID
	}
	if call.Function.Name != "" {
		entry.name = call.Function.Name
	}
	if call.Function.Arguments != "" {
		entry.arguments.WriteString(call.Function.Arguments)
	}
}

func (a *streamAccumulator) response() llm.Response {
	resp := llm.Response{
		Content:   a.content.String(),
		Usage:     a.usage,
		ToolCalls: make([]llm.ToolCall, 0, len(a.toolCalls)),
	}
	indices := make([]int, 0, len(a.toolCalls))
	for index := range a.toolCalls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		entry := a.toolCalls[index]
		resp.ToolCalls = append(resp.ToolCalls, llm.ToolCall{
			ID:        entry.id,
			Name:      entry.name,
			Arguments: normalizeToolArguments(entry.arguments.String()),
		})
	}
	return resp
}

func looksLikeUnsupportedStreamOptions(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	return strings.Contains(message, "stream_options") || strings.Contains(message, "include_usage")
}

func normalizeToolArguments(raw string) json.RawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return json.RawMessage("{}")
	}

	data := []byte(raw)
	if json.Valid(data) {
		return json.RawMessage(data)
	}

	sanitized := sanitizeJSONStringControlChars(data)
	if json.Valid(sanitized) {
		return json.RawMessage(sanitized)
	}

	return json.RawMessage(data)
}

func sanitizeJSONStringControlChars(data []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(data) + 16)

	inString := false
	escaped := false

	for _, b := range data {
		if !inString {
			out.WriteByte(b)
			if b == '"' {
				inString = true
			}
			continue
		}

		if escaped {
			out.WriteByte(b)
			escaped = false
			continue
		}

		switch b {
		case '\\':
			out.WriteByte(b)
			escaped = true
		case '"':
			out.WriteByte(b)
			inString = false
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if b < 0x20 {
				fmt.Fprintf(&out, `\u%04x`, b)
				continue
			}
			out.WriteByte(b)
		}
	}

	return out.Bytes()
}

func toChatMessage(msg llm.Message) chatMessage {
	out := chatMessage{
		Role:       msg.Role,
		Content:    msg.Content,
		ToolCallID: msg.ToolCallID,
		ToolCalls:  make([]chatToolCall, 0, len(msg.ToolCalls)),
	}

	for _, tc := range msg.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, chatToolCall{
			ID:   tc.ID,
			Type: "function",
			Function: chatFunctionCall{
				Name:      tc.Name,
				Arguments: string(tc.Arguments),
			},
		})
	}

	return out
}
