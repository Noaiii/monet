package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"monet/internal/llm"
)

const (
	defaultShellTimeout = 15 * time.Second
	maxShellTimeout     = 2 * time.Minute
	maxShellOutputBytes = 32 * 1024
)

type runCommandTool struct {
	root       string
	allowShell bool
}

func NewRunCommandTool(root string, allowShell bool) Tool {
	return &runCommandTool{root: root, allowShell: allowShell}
}

func (t *runCommandTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "run_command",
		Description: "Run a shell command inside the workspace root.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{
					"type":        "string",
					"description": "Shell command to execute.",
				},
				"timeout_sec": map[string]any{
					"type":        "integer",
					"description": "Optional timeout in seconds. Defaults to 15.",
				},
			},
			"required": []string{"command"},
		},
	}
}

func (t *runCommandTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	if !t.allowShell {
		return "", fmt.Errorf("shell access is disabled; rerun with -allow-shell to enable run_command")
	}

	var input struct {
		Command    string `json:"command"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Command) == "" {
		return "", fmt.Errorf("command is required")
	}

	timeout := defaultShellTimeout
	if input.TimeoutSec > 0 {
		timeout = time.Duration(input.TimeoutSec) * time.Second
		if timeout > maxShellTimeout {
			timeout = maxShellTimeout
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "zsh", "-lc", input.Command)
	cmd.Dir = t.root

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else if runCtx.Err() == context.DeadlineExceeded {
			exitCode = -1
		} else {
			return formatCommandOutput(exitCode, stdout.String(), stderr.String()), err
		}
	}

	return formatCommandOutput(exitCode, stdout.String(), stderr.String()), err
}

func formatCommandOutput(exitCode int, stdout, stderr string) string {
	stdout = trimOutput(stdout)
	stderr = trimOutput(stderr)

	var parts []string
	parts = append(parts, fmt.Sprintf("exit_code: %d", exitCode))
	if stdout != "" {
		parts = append(parts, "stdout:\n"+stdout)
	}
	if stderr != "" {
		parts = append(parts, "stderr:\n"+stderr)
	}
	if len(parts) == 1 {
		parts = append(parts, "stdout:\n<empty>")
	}

	return strings.Join(parts, "\n")
}

func trimOutput(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxShellOutputBytes {
		return s
	}
	return s[:maxShellOutputBytes] + "\n[truncated]"
}
