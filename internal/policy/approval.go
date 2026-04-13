package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"monet/internal/i18n"
	"monet/internal/tools"
	"monet/internal/workspace"
)

type Approver interface {
	Approve(ctx context.Context, req Request) error
}

type Factory func() Approver

type Request struct {
	ToolName   string
	Args       json.RawMessage
	RootDir    string
	Metadata   tools.Metadata
	Permission tools.PermissionDecision
}

type ApprovalError struct {
	message       string
	suppressRetry bool
}

func (e ApprovalError) Error() string {
	return e.message
}

func ShouldSuppressRetry(err error) bool {
	var approvalErr ApprovalError
	return errors.As(err, &approvalErr) && approvalErr.suppressRetry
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
	if !requiresApproval(req) {
		return nil
	}
	if a == nil {
		return fmt.Errorf("approval is required for %s", req.ToolName)
	}
	if a.autoApprove {
		return nil
	}
	assessment := Assess(a.messages, req)
	assessment = decorateApprovalAssessment(a.messages, assessment, req)
	rememberKey := assessment.RememberKey
	if rememberKey == "" {
		rememberKey = req.ToolName
	}
	if a.rememberByKey[rememberKey] {
		return nil
	}
	if !a.interactive || a.input == nil {
		return ApprovalError{
			message:       a.messages.ApprovalRequiredNonInteractive(req.ToolName, assessment.Level),
			suppressRetry: true,
		}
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
			return ApprovalError{
				message:       a.messages.ApprovalDenied(req.ToolName),
				suppressRetry: true,
			}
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

func requiresApproval(req Request) bool {
	switch req.Permission.Outcome {
	case tools.PermissionAllow:
		return false
	case tools.PermissionAsk:
		return true
	}
	if req.Metadata.RequiresApproval {
		return true
	}
	switch req.ToolName {
	case "apply_patch", "run_command", "git_add", "git_commit":
		return true
	default:
		return false
	}
}

// decorateApprovalAssessment adds local workspace context that is useful for
// approval decisions but does not belong in the model-facing tool arguments.
func decorateApprovalAssessment(messages i18n.Messages, assessment Assessment, req Request) Assessment {
	if req.ToolName != "git_commit" || strings.TrimSpace(req.RootDir) == "" {
		return assessment
	}

	snapshot, err := workspace.SnapshotGit(req.RootDir)
	if err != nil || !snapshot.Available {
		return assessment
	}

	lines := []string{strings.TrimSpace(assessment.Summary)}
	if snapshot.Detached {
		lines = append(lines, messages.StatusDetachedHead(), messages.ApprovalWarningDetachedHead())
	} else if branch := strings.TrimSpace(snapshot.Branch); branch != "" {
		lines = append(lines, messages.StatusBranch(branch))
		if isPrimaryBranch(branch) {
			lines = append(lines, messages.ApprovalWarningProtectedBranch(branch))
		}
	}
	if len(snapshot.StagedPaths) == 0 {
		lines = append(lines, messages.ApprovalCommitNoStagedChanges())
	} else {
		lines = append(lines, messages.ApprovalCommitIncludes(previewPaths(snapshot.StagedPaths, 5)))
	}
	if snapshot.Modified > 0 || snapshot.Untracked > 0 {
		lines = append(lines, messages.ApprovalCommitExcludes(snapshot.Modified, snapshot.Untracked))
	}
	assessment.Summary = joinNonEmptyLines(lines...)
	return assessment
}

func isPrimaryBranch(branch string) bool {
	switch strings.TrimSpace(strings.ToLower(branch)) {
	case "main", "master":
		return true
	default:
		return false
	}
}

func joinNonEmptyLines(lines ...string) string {
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			filtered = append(filtered, trimmed)
		}
	}
	return strings.Join(filtered, "\n")
}

func previewPaths(paths []string, limit int) string {
	if len(paths) == 0 {
		return ""
	}
	if limit <= 0 || len(paths) <= limit {
		return strings.Join(paths, ", ")
	}
	return strings.Join(paths[:limit], ", ") + ", ..."
}
