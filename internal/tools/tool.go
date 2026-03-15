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

type ChoiceOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type ChoicePrompter interface {
	PromptChoice(ctx context.Context, prompt string, options []ChoiceOption) (ChoiceOption, error)
}

type Options struct {
	RootDir        string
	SkillsDir      string
	AllowShell     bool
	ChoicePrompter ChoicePrompter
}

func Default(opts Options) []Tool {
	return []Tool{
		NewListFilesTool(opts.RootDir),
		NewReadFileTool(opts.RootDir),
		NewSearchTextTool(opts.RootDir),
		NewListSkillResourcesTool(opts.SkillsDir),
		NewReadSkillResourceTool(opts.SkillsDir),
		NewGitStatusTool(opts.RootDir),
		NewGitDiffTool(opts.RootDir),
		NewGitAddTool(opts.RootDir),
		NewGitCommitTool(opts.RootDir),
		NewApplyPatchTool(opts.RootDir),
		NewRunCommandTool(opts.RootDir, opts.AllowShell),
		NewAskUserChoiceTool(opts.ChoicePrompter),
	}
}
