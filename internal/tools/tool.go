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

func Default(rootDir string, allowShell bool) []Tool {
	return []Tool{
		NewListFilesTool(rootDir),
		NewReadFileTool(rootDir),
		NewSearchTextTool(rootDir),
		NewGitStatusTool(rootDir),
		NewGitDiffTool(rootDir),
		NewGitAddTool(rootDir),
		NewGitCommitTool(rootDir),
		NewApplyPatchTool(rootDir),
		NewRunCommandTool(rootDir, allowShell),
	}
}
