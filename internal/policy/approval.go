package policy

import (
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

type lineReader interface {
	ReadLine(prompt string, out io.Writer) (string, error)
}

type CLIApprover struct {
	input         lineReader
	out           io.Writer
	autoApprove   bool
	interactive   bool
	rememberByKey map[string]bool
	messages      i18n.Messages
	beforePrompt  func()
	afterPrompt   func()
}

func NewCLIApprover(input lineReader, out io.Writer, interactive bool, autoApprove bool, messages i18n.Messages) *CLIApprover {
	return &CLIApprover{
		input:         input,
		out:           out,
		autoApprove:   autoApprove,
		interactive:   interactive,
		rememberByKey: make(map[string]bool),
		messages:      messages,
	}
}

func (a *CLIApprover) SetPromptHooks(beforePrompt, afterPrompt func()) {
	if a == nil {
		return
	}
	a.beforePrompt = beforePrompt
	a.afterPrompt = afterPrompt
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
	assessment := Assess(a.messages, req)
	rememberKey := assessment.RememberKey
	if rememberKey == "" {
		rememberKey = req.ToolName
	}
	if a.rememberByKey[rememberKey] {
		return nil
	}
	if !a.interactive || a.input == nil {
		return errors.New(a.messages.ApprovalRequiredNonInteractive(req.ToolName, assessment.Level))
	}
	if a.beforePrompt != nil {
		a.beforePrompt()
	}
	defer func() {
		if a.afterPrompt != nil {
			a.afterPrompt()
		}
	}()

	for {
		fmt.Fprintln(a.out, a.messages.ApproveTool(req.ToolName))
		fmt.Fprintln(a.out, a.messages.ApprovalRisk(assessment.Level))
		if strings.TrimSpace(assessment.Reason) != "" {
			fmt.Fprintln(a.out, a.messages.ApprovalReason(assessment.Reason))
		}
		if strings.TrimSpace(assessment.Summary) != "" {
			fmt.Fprintln(a.out, a.messages.ApprovalSummary(assessment.Summary))
		}
		line, err := a.input.ReadLine(a.messages.ApproveOptions(), a.out)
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
			a.rememberByKey[rememberKey] = true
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
