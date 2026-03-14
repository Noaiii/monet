package policy

import (
	"bufio"
	"bytes"
	"context"
	"testing"

	"monet/internal/i18n"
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

func TestCLIApproverAllowsAndRemembersByTool(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	input := bytes.NewBufferString("a\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false, messages)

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
	input := bytes.NewBufferString("a\ny\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false, messages)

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
	input := bytes.NewBufferString("n\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false, messages)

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
	input := bytes.NewBufferString("y\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false, messages)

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
