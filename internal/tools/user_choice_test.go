package tools

import (
	"context"
	"encoding/json"
	"testing"
)

func TestAskUserChoiceReturnsSelection(t *testing.T) {
	prompter := &fakeChoicePrompter{
		selected: ChoiceOption{
			ID:          "minimal_fix",
			Label:       "最小修复",
			Description: "只修当前问题",
		},
	}

	tool := NewAskUserChoiceTool(prompter)
	args, err := json.Marshal(map[string]any{
		"prompt": "你希望采用哪种方案？",
		"options": []map[string]any{
			{
				"id":    "minimal_fix",
				"label": "最小修复",
			},
			{
				"id":    "refactor",
				"label": "顺手重构",
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if prompter.prompt != "你希望采用哪种方案？" {
		t.Fatalf("unexpected prompt: %q", prompter.prompt)
	}

	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if got["selected_id"] != "minimal_fix" || got["selected_label"] != "最小修复" {
		t.Fatalf("unexpected selection: %+v", got)
	}
}

func TestAskUserChoiceRejectsMissingPrompt(t *testing.T) {
	tool := NewAskUserChoiceTool(&fakeChoicePrompter{})
	if _, err := tool.Call(context.Background(), []byte(`{"options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`)); err == nil {
		t.Fatal("expected missing prompt error")
	}
}

func TestAskUserChoiceRejectsNonInteractiveUse(t *testing.T) {
	tool := NewAskUserChoiceTool(nil)
	if _, err := tool.Call(context.Background(), []byte(`{"prompt":"pick","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`)); err == nil {
		t.Fatal("expected non-interactive error")
	}
}

type fakeChoicePrompter struct {
	prompt   string
	options  []ChoiceOption
	selected ChoiceOption
}

func (p *fakeChoicePrompter) PromptChoice(_ context.Context, prompt string, options []ChoiceOption) (ChoiceOption, error) {
	p.prompt = prompt
	p.options = append([]ChoiceOption(nil), options...)
	return p.selected, nil
}
