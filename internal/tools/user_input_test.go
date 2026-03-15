package tools

import (
	"context"
	"encoding/json"
	"testing"
)

func TestAskUserInputReturnsAnswer(t *testing.T) {
	prompter := &fakeTextPrompter{
		answer: "tank_battle.html",
	}

	tool := NewAskUserInputTool(prompter)
	args, err := json.Marshal(map[string]any{
		"prompt":   "请补充文件名",
		"guidance": "例如 tank_battle.html",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if prompter.request.Prompt != "请补充文件名" {
		t.Fatalf("unexpected prompt: %+v", prompter.request)
	}

	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if got["answer"] != "tank_battle.html" {
		t.Fatalf("unexpected answer: %+v", got)
	}
}

func TestAskUserInputRejectsMissingPrompt(t *testing.T) {
	tool := NewAskUserInputTool(&fakeTextPrompter{})
	if _, err := tool.Call(context.Background(), []byte(`{"guidance":"hint"}`)); err == nil {
		t.Fatal("expected missing prompt error")
	}
}

func TestAskUserInputRejectsNonInteractiveUse(t *testing.T) {
	tool := NewAskUserInputTool(nil)
	if _, err := tool.Call(context.Background(), []byte(`{"prompt":"name?"}`)); err == nil {
		t.Fatal("expected non-interactive error")
	}
}

type fakeTextPrompter struct {
	request TextPromptRequest
	answer  string
}

func (p *fakeTextPrompter) PromptText(_ context.Context, request TextPromptRequest) (string, error) {
	p.request = request
	return p.answer, nil
}
