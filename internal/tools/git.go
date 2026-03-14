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

type gitAddTool struct {
	root string
}

func NewGitAddTool(root string) Tool {
	return &gitAddTool{root: root}
}

func (t *gitAddTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "git_add",
		Description: "Stage specific files or directories inside the workspace.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"paths": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "string",
					},
					"description": "One or more file or directory paths relative to the workspace root.",
				},
			},
			"required": []string{"paths"},
		},
	}
}

func (t *gitAddTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	paths, err := gitScopePaths(t.root, input.Paths)
	if err != nil {
		return "", err
	}

	addArgs := append([]string{"add", "--"}, paths...)
	if _, err := runGit(ctx, t.root, addArgs...); err != nil {
		return "", err
	}

	statArgs := append([]string{"diff", "--cached", "--stat", "--"}, paths...)
	stat, err := runGit(ctx, t.root, statArgs...)
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(stat) == "" {
		return "staged paths: " + strings.Join(paths, ", "), nil
	}
	return "staged paths: " + strings.Join(paths, ", ") + "\n" + stat, nil
}

type gitCommitTool struct {
	root string
}

func NewGitCommitTool(root string) Tool {
	return &gitCommitTool{root: root}
}

func (t *gitCommitTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "git_commit",
		Description: "Create a git commit from already staged changes in the workspace root repository.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message": map[string]any{
					"type":        "string",
					"description": "Commit message to use.",
				},
			},
			"required": []string{"message"},
		},
	}
}

func (t *gitCommitTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Message) == "" {
		return "", fmt.Errorf("commit message is required")
	}

	prefix, err := gitWorkspacePrefix(ctx, t.root)
	if err != nil {
		return "", err
	}
	if prefix != "" {
		return "", fmt.Errorf("git_commit requires the workspace root to be the git repository root")
	}

	stagedSummary, err := runGit(ctx, t.root, "diff", "--cached", "--stat", "--", ".")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(stagedSummary) == "" {
		return "", fmt.Errorf("no staged changes to commit")
	}

	if _, err := runGit(ctx, t.root, "commit", "--message", input.Message, "--no-gpg-sign"); err != nil {
		return "", err
	}

	hash, err := runGit(ctx, t.root, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", err
	}

	return strings.Join([]string{
		"commit: " + hash,
		"message: " + input.Message,
		"summary:",
		stagedSummary,
	}, "\n"), nil
}

func gitWorkspacePrefix(ctx context.Context, root string) (string, error) {
	out, err := runGit(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func gitScopePaths(root string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one path is required")
	}

	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		_, rel, err := resolvePath(root, path)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one path is required")
	}
	return out, nil
}
