package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"monet/internal/llm"
)

const (
	defaultGitDiffContext = 3
	maxGitDiffContext     = 20
	maxGitOutputBytes     = 64 * 1024
)

type gitStatusTool struct {
	root string
}

func NewGitStatusTool(root string) Tool {
	return &gitStatusTool{root: root}
}

func (t *gitStatusTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "git_status",
		Description: "Show git status for the workspace or an optional path inside it.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Optional file or directory path relative to the workspace root.",
				},
				"include_untracked": map[string]any{
					"type":        "boolean",
					"description": "Whether to include untracked files. Defaults to true.",
				},
			},
		},
	}
}

func (t *gitStatusTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path             string `json:"path"`
		IncludeUntracked *bool  `json:"include_untracked"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	scope, err := gitScopePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	statusArgs := []string{"status", "--short", "--branch"}
	if input.IncludeUntracked != nil && !*input.IncludeUntracked {
		statusArgs = append(statusArgs, "--untracked-files=no")
	}
	statusArgs = append(statusArgs, "--", scope)

	out, err := runGit(ctx, t.root, statusArgs...)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) == "" {
		return "working tree clean", nil
	}
	return out, nil
}

type gitDiffTool struct {
	root string
}

func NewGitDiffTool(root string) Tool {
	return &gitDiffTool{root: root}
}

func (t *gitDiffTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "git_diff",
		Description: "Show git diff for the workspace or an optional path inside it.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Optional file or directory path relative to the workspace root.",
				},
				"cached": map[string]any{
					"type":        "boolean",
					"description": "Show staged changes instead of unstaged changes.",
				},
				"context_lines": map[string]any{
					"type":        "integer",
					"description": "Number of surrounding context lines. Defaults to 3 and is capped at 20.",
				},
			},
		},
	}
}

func (t *gitDiffTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path         string `json:"path"`
		Cached       bool   `json:"cached"`
		ContextLines int    `json:"context_lines"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	scope, err := gitScopePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	contextLines := input.ContextLines
	if contextLines <= 0 {
		contextLines = defaultGitDiffContext
	}
	if contextLines > maxGitDiffContext {
		contextLines = maxGitDiffContext
	}

	diffArgs := []string{"diff", "--no-ext-diff", fmt.Sprintf("--unified=%d", contextLines)}
	if input.Cached {
		diffArgs = append(diffArgs, "--cached")
	}
	diffArgs = append(diffArgs, "--", scope)

	out, err := runGit(ctx, t.root, diffArgs...)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) == "" {
		return "no diff", nil
	}
	return out, nil
}

func gitScopePath(root, path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return ".", nil
	}

	_, rel, err := resolvePath(root, path)
	if err != nil {
		return "", err
	}
	return rel, nil
}

func runGit(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if strings.Contains(message, "not a git repository") {
			return "", fmt.Errorf("workspace is not inside a git repository")
		}
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args, " "), trimGitOutput(message))
	}

	return trimGitOutput(stdout.String()), nil
}

func trimGitOutput(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxGitOutputBytes {
		return s
	}
	return s[:maxGitOutputBytes] + "\n[truncated]"
}
