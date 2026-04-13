package policy

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"monet/internal/i18n"
	"monet/internal/tools"
)

func TestCLIApproverAutoApprove(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, true, messages)
	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

func TestCLIApproverRejectsNonInteractiveMutation(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, false, messages)
	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err == nil {
		t.Fatal("expected approval error")
	}
}

func TestCLIApproverRejectsNonInteractiveSensitiveRead(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, false, messages)
	err = approver.Approve(context.Background(), Request{
		ToolName: "read_file",
		Args:     []byte(`{"path":".env"}`),
		Metadata: tools.Metadata{ReadOnly: true},
		Permission: tools.PermissionDecision{
			Outcome: tools.PermissionAsk,
			Level:   RiskHigh,
			Code:    tools.PermissionCodeSensitivePath,
			Paths:   []string{".env"},
		},
	})
	if err == nil {
		t.Fatal("expected approval error")
	}
	if !ShouldSuppressRetry(err) {
		t.Fatalf("expected retry suppression for non-interactive approval error, got %v", err)
	}
}

func TestCLIApproverAllowsAndRemembersByTool(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"a"}}, &output, true, false, messages)

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"git status"}`),
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"git diff -- README.md"}`),
	}); err != nil {
		t.Fatalf("approve remembered: %v", err)
	}
}

func TestCLIApproverAlwaysScopesToRiskBucket(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"a", "y"}}, &output, true, false, messages)

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"git status"}`),
	}); err != nil {
		t.Fatalf("approve read-only: %v", err)
	}

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"go build ./..."}`),
	}); err != nil {
		t.Fatalf("approve mutating: %v", err)
	}

	if got := bytes.Count(output.Bytes(), []byte("Approve run_command?")); got != 2 {
		t.Fatalf("expected 2 prompts, got %d in %q", got, output.String())
	}
}

func TestCLIApproverDenies(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"n"}}, &output, true, false, messages)

	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err == nil {
		t.Fatal("expected deny error")
	}
}

func TestCLIApproverRejectsNonInteractiveGitMutation(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, false, messages)
	if err := approver.Approve(context.Background(), Request{ToolName: "git_commit"}); err == nil {
		t.Fatal("expected approval error")
	}
}

func TestCLIApproverRendersRiskReasonAndSummary(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &output, true, false, messages)

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"git status"}`),
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	rendered := output.String()
	for _, want := range []string{"风险等级", "原因", "摘要", "命令: git status"} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestCLIApproverShowsRequestedShellInSummary(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &output, true, false, messages)

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"echo hi","shell":"bash"}`),
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if rendered := output.String(); !bytes.Contains([]byte(rendered), []byte("命令: [bash] echo hi")) {
		t.Fatalf("missing bash summary in %q", rendered)
	}
}

func TestCLIApproverGitCommitShowsPrimaryBranchWarning(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	root := initGitRepo(t)

	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &output, true, false, messages)
	if err := approver.Approve(context.Background(), Request{
		ToolName: "git_commit",
		Args:     []byte(`{"message":"test commit"}`),
		RootDir:  root,
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	rendered := output.String()
	for _, want := range []string{
		messages.StatusBranch("main"),
		messages.ApprovalWarningProtectedBranch("main"),
	} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestCLIApproverGitCommitShowsIncludedAndExcludedChanges(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	root := initGitRepoWithCommit(t)
	if err := os.WriteFile(filepath.Join(root, "staged.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatalf("write staged file: %v", err)
	}
	runGit(t, root, "add", "staged.txt")
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("updated\n"), 0o644); err != nil {
		t.Fatalf("write tracked file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra.txt"), []byte("extra\n"), 0o644); err != nil {
		t.Fatalf("write extra file: %v", err)
	}

	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &output, true, false, messages)
	if err := approver.Approve(context.Background(), Request{
		ToolName: "git_commit",
		Args:     []byte(`{"message":"test commit"}`),
		RootDir:  root,
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	rendered := output.String()
	for _, want := range []string{
		messages.ApprovalCommitIncludes("staged.txt"),
		messages.ApprovalCommitExcludes(1, 1),
	} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestCLIApproverGitCommitShowsDetachedHeadWarning(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	root := initGitRepoWithCommit(t)
	runGit(t, root, "checkout", "--detach")

	var output bytes.Buffer
	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &output, true, false, messages)
	if err := approver.Approve(context.Background(), Request{
		ToolName: "git_commit",
		Args:     []byte(`{"message":"test commit"}`),
		RootDir:  root,
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	rendered := output.String()
	for _, want := range []string{
		messages.StatusDetachedHead(),
		messages.ApprovalWarningDetachedHead(),
	} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestCLIApproverRunsPromptHooks(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	approver := NewCLIApprover(&stubLineReader{lines: []string{"y"}}, &bytes.Buffer{}, true, false, messages)
	var beforeCalls int
	var afterCalls int
	approver.SetPromptHooks(
		func() { beforeCalls++ },
		func() { afterCalls++ },
	)

	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if beforeCalls != 1 || afterCalls != 1 {
		t.Fatalf("unexpected hook calls: before=%d after=%d", beforeCalls, afterCalls)
	}
}

type stubLineReader struct {
	lines []string
	index int
}

func (r *stubLineReader) ReadLine(_ string, _ io.Writer) (string, error) {
	if r.index >= len(r.lines) {
		return "", io.EOF
	}
	line := r.lines[r.index]
	r.index++
	return line + "\n", nil
}

func initGitRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	runGit(t, root, "init", "-b", "main")
	return root
}

func initGitRepoWithCommit(t *testing.T) string {
	t.Helper()

	root := initGitRepo(t)
	runGit(t, root, "config", "user.name", "Test User")
	runGit(t, root, "config", "user.email", "test@example.com")
	path := filepath.Join(root, "tracked.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write tracked file: %v", err)
	}
	runGit(t, root, "add", "tracked.txt")
	runGit(t, root, "commit", "-m", "initial")
	return root
}

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}
