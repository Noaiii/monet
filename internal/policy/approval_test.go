package policy

import (
	"bufio"
	"bytes"
	"context"
	"testing"
)

func TestCLIApproverAutoApprove(t *testing.T) {
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, true)
	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

func TestCLIApproverRejectsNonInteractiveMutation(t *testing.T) {
	approver := NewCLIApprover(nil, &bytes.Buffer{}, false, false)
	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err == nil {
		t.Fatal("expected approval error")
	}
}

func TestCLIApproverAllowsAndRemembersByTool(t *testing.T) {
	input := bytes.NewBufferString("a\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false)

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"go test ./..."}`),
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if err := approver.Approve(context.Background(), Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"go build ./..."}`),
	}); err != nil {
		t.Fatalf("approve remembered: %v", err)
	}
}

func TestCLIApproverDenies(t *testing.T) {
	input := bytes.NewBufferString("n\n")
	var output bytes.Buffer
	approver := NewCLIApprover(bufio.NewReader(input), &output, true, false)

	if err := approver.Approve(context.Background(), Request{ToolName: "apply_patch"}); err == nil {
		t.Fatal("expected deny error")
	}
}
