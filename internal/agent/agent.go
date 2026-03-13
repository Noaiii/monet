package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"monet/internal/llm"
	"monet/internal/tools"
)

type Config struct {
	RootDir  string
	MaxSteps int
	Client   llm.Client
	Tools    []tools.Tool
}

type Agent struct {
	rootDir  string
	maxSteps int
	client   llm.Client
	tools    map[string]tools.Tool
	toolDefs []llm.ToolDef
}

func New(cfg Config) *Agent {
	toolMap := make(map[string]tools.Tool, len(cfg.Tools))
	toolDefs := make([]llm.ToolDef, 0, len(cfg.Tools))

	for _, tool := range cfg.Tools {
		def := tool.Definition()
		toolMap[def.Name] = tool
		toolDefs = append(toolDefs, def)
	}

	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 8
	}

	return &Agent{
		rootDir:  cfg.RootDir,
		maxSteps: maxSteps,
		client:   cfg.Client,
		tools:    toolMap,
		toolDefs: toolDefs,
	}
}

func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	return a.NewSession().RunTurn(ctx, prompt)
}

type Session struct {
	agent    *Agent
	messages []llm.Message
}

func (a *Agent) NewSession() *Session {
	return &Session{
		agent:    a,
		messages: nil,
	}
}

func (s *Session) RunTurn(ctx context.Context, prompt string) (string, error) {
	if s == nil || s.agent == nil {
		return "", fmt.Errorf("session is nil")
	}
	if s.agent.client == nil {
		return "", fmt.Errorf("client is nil")
	}
	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("prompt is empty")
	}

	messages := append([]llm.Message{}, s.messages...)
	messages = append(messages, llm.Message{
		Role:    "user",
		Content: prompt,
	})

	result, nextMessages, err := s.agent.runWithMessages(ctx, messages)
	if err != nil {
		return "", err
	}

	s.messages = nextMessages
	return result, nil
}

func (a *Agent) runWithMessages(ctx context.Context, messages []llm.Message) (string, []llm.Message, error) {
	if a.client == nil {
		return "", nil, fmt.Errorf("client is nil")
	}

	for step := 0; step < a.maxSteps; step++ {
		resp, err := a.client.Create(ctx, llm.Request{
			SystemPrompt: a.systemPrompt(),
			Messages:     messages,
			Tools:        a.toolDefs,
		})
		if err != nil {
			return "", nil, err
		}

		if len(resp.ToolCalls) == 0 {
			if strings.TrimSpace(resp.Content) == "" {
				return "", nil, fmt.Errorf("model returned an empty final response")
			}
			messages = append(messages, llm.Message{
				Role:    "assistant",
				Content: resp.Content,
			})
			return resp.Content, messages, nil
		}

		messages = append(messages, llm.Message{
			Role:      "assistant",
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		for _, call := range resp.ToolCalls {
			messages = append(messages, llm.Message{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    a.executeTool(ctx, call),
			})
		}
	}

	return "", nil, fmt.Errorf("maximum step count exceeded (%d)", a.maxSteps)
}

func (a *Agent) executeTool(ctx context.Context, call llm.ToolCall) string {
	tool, ok := a.tools[call.Name]
	if !ok {
		return "ERROR: unknown tool " + call.Name
	}

	args := call.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}

	out, err := tool.Call(ctx, args)
	if err != nil {
		if strings.TrimSpace(out) != "" {
			return "ERROR: " + err.Error() + "\n" + out
		}
		return "ERROR: " + err.Error()
	}

	return out
}

func (a *Agent) systemPrompt() string {
	return fmt.Sprintf(
		"You are Monet, a local coding agent operating inside workspace root %q.\n"+
			"Use tools when necessary. Prefer inspecting files before editing them.\n"+
			"Use apply_patch for code changes and keep each hunk small with enough context to be unique.\n"+
			"Only reference paths inside the workspace root. Keep edits minimal and focused.\n"+
			"When you have enough information, answer the user directly.",
		a.rootDir,
	)
}
