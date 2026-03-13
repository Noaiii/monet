package agent

import (
	"context"
	"testing"

	"monet/internal/llm"
)

func TestSessionKeepsHistoryAcrossTurns(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "first answer"},
			{Content: "second answer"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()

	if _, err := session.RunTurn(context.Background(), "first question"); err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "second question"); err != nil {
		t.Fatalf("second turn: %v", err)
	}

	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	second := client.requests[1]
	if len(second.Messages) != 3 {
		t.Fatalf("unexpected second turn message count: %d", len(second.Messages))
	}
	if second.Messages[0].Role != "user" || second.Messages[0].Content != "first question" {
		t.Fatalf("missing first user message: %+v", second.Messages[0])
	}
	if second.Messages[1].Role != "assistant" || second.Messages[1].Content != "first answer" {
		t.Fatalf("missing first assistant message: %+v", second.Messages[1])
	}
	if second.Messages[2].Role != "user" || second.Messages[2].Content != "second question" {
		t.Fatalf("missing second user message: %+v", second.Messages[2])
	}
}

func TestSessionSystemAdditionIsIncluded(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "ok"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	session.SetSystemAddition("skills", "## Skill: backend-review\nUse it when relevant.")

	if _, err := session.RunTurn(context.Background(), "review this change"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	if len(client.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	if got := client.requests[0].SystemPrompt; got == "" || got == runner.systemPrompt() {
		t.Fatalf("expected enriched system prompt, got: %q", got)
	}
}

type fakeClient struct {
	responses []llm.Response
	requests  []llm.Request
}

func (c *fakeClient) Create(_ context.Context, req llm.Request) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	return resp, nil
}
