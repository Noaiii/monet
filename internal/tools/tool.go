package tools

import (
	"context"
	"encoding/json"

	"monet/internal/llm"
)

type Tool interface {
	Definition() llm.ToolDef
	Call(ctx context.Context, args json.RawMessage) (string, error)
}

type ArgumentValidator interface {
	ValidateArgs(args json.RawMessage) error
}

// ArgumentNormalizer lets a tool repair or canonicalize near-valid arguments
// before approval, validation, and execution all consume the same payload.
type ArgumentNormalizer interface {
	NormalizeArgs(args json.RawMessage) (json.RawMessage, error)
}

type ChoiceOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type ChoicePrompter interface {
	PromptChoice(ctx context.Context, prompt string, options []ChoiceOption) (ChoiceOption, error)
}

// TextPromptRequest describes a single-line clarification that must be
// answered synchronously before the current tool loop can continue.
type TextPromptRequest struct {
	Prompt     string `json:"prompt"`
	Guidance   string `json:"guidance,omitempty"`
	AllowEmpty bool   `json:"allow_empty,omitempty"`
}

// TextPrompter collects a short free-form clarification from the user.
type TextPrompter interface {
	PromptText(ctx context.Context, request TextPromptRequest) (string, error)
}

// UserPrompter groups the interactive prompts that tools can use without
// depending on console-specific implementation details.
type UserPrompter interface {
	ChoicePrompter
	TextPrompter
}

type Options struct {
	RootDir      string
	SkillsDir    string
	AllowShell   bool
	UserPrompter UserPrompter
}

func Default(opts Options) []Tool {
	tools := []Tool{
		NewListFilesTool(opts.RootDir),
		NewReadFileTool(opts.RootDir),
		NewSearchTextTool(opts.RootDir),
		NewListSkillResourcesTool(opts.SkillsDir),
		NewReadSkillResourceTool(opts.SkillsDir),
		NewGitStatusTool(opts.RootDir),
		NewGitDiffTool(opts.RootDir),
		NewGitPreparePRTool(opts.RootDir),
		NewGitAddTool(opts.RootDir),
		NewGitCommitTool(opts.RootDir),
		NewApplyPatchTool(opts.RootDir),
		NewAskUserInputTool(opts.UserPrompter),
		NewAskUserChoiceTool(opts.UserPrompter),
	}

	// Keep shell execution opt-in at the capability boundary so the model never
	// plans around run_command unless the user explicitly enabled it.
	if opts.AllowShell {
		tools = append(tools, NewRunCommandTool(opts.RootDir, true))
	}

	return tools
}
