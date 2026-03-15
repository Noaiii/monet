package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"monet/internal/llm"
)

type askUserInputTool struct {
	prompter TextPrompter
}

// NewAskUserInputTool returns the clarification tool used when the model needs
// one missing user-supplied constraint before continuing the current task.
func NewAskUserInputTool(prompter TextPrompter) Tool {
	return &askUserInputTool{prompter: prompter}
}

func (t *askUserInputTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "ask_user_input",
		Description: "Ask the user for a short free-form clarification when a missing constraint blocks progress and the assistant should not guess.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"prompt": map[string]any{
					"type":        "string",
					"description": "A short question explaining what information the assistant needs from the user.",
				},
				"guidance": map[string]any{
					"type":        "string",
					"description": "Optional one-line context or example that helps the user answer.",
				},
				"allow_empty": map[string]any{
					"type":        "boolean",
					"description": "Whether the user may intentionally submit an empty answer.",
				},
			},
			"required": []string{"prompt"},
		},
	}
}

func (t *askUserInputTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var input TextPromptRequest
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return "", fmt.Errorf("prompt is required")
	}
	if t.prompter == nil {
		return "", fmt.Errorf("user input is unavailable; rerun in interactive mode")
	}

	answer, err := t.prompter.PromptText(ctx, input)
	if err != nil {
		return "", err
	}

	content, err := json.Marshal(map[string]any{
		"answer": answer,
	})
	if err != nil {
		return "", fmt.Errorf("marshal answer: %w", err)
	}
	return string(content), nil
}
