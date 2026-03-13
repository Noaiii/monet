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

type Request struct {
	SystemPrompt string
	Messages     []Message
	Tools        []ToolDef
}

type Response struct {
	Content   string
	ToolCalls []ToolCall
}

type Client interface {
	Create(ctx context.Context, req Request) (Response, error)
}
