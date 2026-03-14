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

func Default(rootDir, skillsDir string, allowShell bool) []Tool {
	return []Tool{
		NewListFilesTool(rootDir),
		NewReadFileTool(rootDir),
		NewSearchTextTool(rootDir),
		NewListSkillResourcesTool(skillsDir),
		NewReadSkillResourceTool(skillsDir),
		NewGitStatusTool(rootDir),
		NewGitDiffTool(rootDir),
		NewGitAddTool(rootDir),
		NewGitCommitTool(rootDir),
		NewApplyPatchTool(rootDir),
		NewRunCommandTool(rootDir, allowShell),
	}
}
