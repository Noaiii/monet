package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"monet/internal/llm"
)

type askUserChoiceTool struct {
	prompter ChoicePrompter
}

func NewAskUserChoiceTool(prompter ChoicePrompter) Tool {
	return &askUserChoiceTool{prompter: prompter}
}

func (t *askUserChoiceTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "ask_user_choice",
		Description: "Ask the user to choose one option when the task has multiple valid paths and the assistant should not guess.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"prompt": map[string]any{
					"type":        "string",
					"description": "A short question explaining what decision the user needs to make.",
				},
				"options": map[string]any{
					"type":        "array",
					"description": "Two or more options for the user to choose from.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id": map[string]any{
								"type":        "string",
								"description": "Stable option identifier returned to the assistant.",
							},
							"label": map[string]any{
								"type":        "string",
								"description": "User-facing short option label.",
							},
							"description": map[string]any{
								"type":        "string",
								"description": "Optional one-line explanation of the option.",
							},
						},
						"required": []string{"id", "label"},
					},
				},
			},
			"required": []string{"prompt", "options"},
		},
	}
}

func (t *askUserChoiceTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	if t.prompter == nil {
		return "", fmt.Errorf("user choice is unavailable; rerun in interactive mode")
	}

	var input struct {
		Prompt  string         `json:"prompt"`
		Options []ChoiceOption `json:"options"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return "", fmt.Errorf("prompt is required")
	}
	if len(input.Options) < 2 {
		return "", fmt.Errorf("at least two options are required")
	}
	for i, option := range input.Options {
		if strings.TrimSpace(option.ID) == "" {
			return "", fmt.Errorf("options[%d].id is required", i)
		}
		if strings.TrimSpace(option.Label) == "" {
			return "", fmt.Errorf("options[%d].label is required", i)
		}
	}

	selected, err := t.prompter.PromptChoice(ctx, input.Prompt, input.Options)
	if err != nil {
		return "", err
	}

	content, err := json.Marshal(map[string]any{
		"selected_id":          selected.ID,
		"selected_label":       selected.Label,
		"selected_description": selected.Description,
	})
	if err != nil {
		return "", fmt.Errorf("marshal selected option: %w", err)
	}
	return string(content), nil
}
