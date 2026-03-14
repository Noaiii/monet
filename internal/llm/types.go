package llm

import (
	"context"
	"encoding/json"
)

type ToolDef struct {
	Name        string
	Description string
	JSONSchema  map[string]any
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

type Message struct {
	Role       string
	Content    string
	ToolCallID string
	ToolCalls  []ToolCall
}

type Usage struct {
	InputTokens  int `json:"input_tokens,omitempty"`
	OutputTokens int `json:"output_tokens,omitempty"`
	TotalTokens  int `json:"total_tokens,omitempty"`
}

func (u Usage) IsZero() bool {
	return u.InputTokens == 0 && u.OutputTokens == 0 && u.TotalTokens == 0
}

func (u Usage) Add(other Usage) Usage {
	return Usage{
		InputTokens:  u.InputTokens + other.InputTokens,
		OutputTokens: u.OutputTokens + other.OutputTokens,
		TotalTokens:  u.TotalTokens + other.TotalTokens,
	}
}

type Request struct {
	SystemPrompt string
	Messages     []Message
	Tools        []ToolDef
}

type Response struct {
	Content   string
	ToolCalls []ToolCall
	Usage     Usage
}

type StreamChunk struct {
	Content string
}

type Client interface {
	Create(ctx context.Context, req Request) (Response, error)
}

type StreamingClient interface {
	Client
	CreateStream(ctx context.Context, req Request, onChunk func(StreamChunk) error) (Response, error)
}
