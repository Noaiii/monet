package policy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"monet/internal/i18n"
)

type Approver interface {
	Approve(ctx context.Context, req Request) error
}

type Factory func() Approver

type Request struct {
	ToolName string
	Args     json.RawMessage
}

type CLIApprover struct {
	reader         *bufio.Reader
	out            io.Writer
	autoApprove    bool
	interactive    bool
	rememberByTool map[string]bool
	messages       i18n.Messages
}

func NewCLIApprover(reader *bufio.Reader, out io.Writer, interactive bool, autoApprove bool, messages i18n.Messages) *CLIApprover {
	return &CLIApprover{
		reader:         reader,
		out:            out,
		autoApprove:    autoApprove,
		interactive:    interactive,
		rememberByTool: make(map[string]bool),
		messages:       messages,
	}
}

func (a *CLIApprover) Approve(_ context.Context, req Request) error {
	if !requiresApproval(req.ToolName) {
		return nil
	}
	if a == nil {
		return fmt.Errorf("approval is required for %s", req.ToolName)
	}
	if a.autoApprove {
		return nil
	}
	if a.rememberByTool[req.ToolName] {
		return nil
	}
	if !a.interactive || a.reader == nil {
		return errors.New(a.messages.ApprovalRequiredNonInteractive(req.ToolName))
	}

	for {
		fmt.Fprintln(a.out, a.messages.ApproveTool(req.ToolName))
		fmt.Fprintln(a.out, summarizeRequest(req))
		fmt.Fprint(a.out, a.messages.ApproveOptions())

		line, err := a.reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return fmt.Errorf("read approval input: %w", err)
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			fmt.Fprintln(a.out)
			return nil
		case "n", "no":
			fmt.Fprintln(a.out)
			return errors.New(a.messages.ApprovalDenied(req.ToolName))
		case "a", "always":
			a.rememberByTool[req.ToolName] = true
			fmt.Fprintln(a.out)
			return nil
		case "":
			if err == io.EOF {
				return errors.New(a.messages.ApprovalDenied(req.ToolName))
			}
		}

		fmt.Fprintln(a.out, a.messages.ApprovalInputRetry())
		fmt.Fprintln(a.out)
	}
}

func requiresApproval(toolName string) bool {
	switch toolName {
	case "apply_patch", "run_command", "git_add", "git_commit":
		return true
	default:
		return false
	}
}

func summarizeRequest(req Request) string {
	switch req.ToolName {
	case "run_command":
		var input struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && strings.TrimSpace(input.Command) != "" {
			return "Command: " + input.Command
		}
	case "apply_patch":
		var input struct {
			Patch string `json:"patch"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && strings.TrimSpace(input.Patch) != "" {
			return "Patch preview:\n" + previewPatch(input.Patch)
		}
	case "git_add":
		var input struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && len(input.Paths) > 0 {
			return "Paths: " + strings.Join(input.Paths, ", ")
		}
	case "git_commit":
		var input struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && strings.TrimSpace(input.Message) != "" {
			return "Commit message: " + input.Message
		}
	}

	raw := strings.TrimSpace(string(req.Args))
	if raw == "" {
		return "No arguments."
	}
	if len(raw) > 400 {
		raw = raw[:400] + "\n[truncated]"
	}
	return raw
}

func previewPatch(patch string) string {
	lines := strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n")
	if len(lines) > 12 {
		lines = append(lines[:12], "[truncated]")
	}
	return strings.Join(lines, "\n")
}
