package console

import (
	"bytes"
	"context"
	"testing"
	"time"

	"monet/internal/agent"
	"monet/internal/i18n"
)

func TestEventReporterPrintsToolCalls(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:     "tool_call",
		ToolName: "read_file",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if got := out.String(); got == "" || !bytes.Contains([]byte(got), []byte("read_file")) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func TestEventReporterPrintsToolFailures(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:     "tool_result",
		ToolName: "run_command",
		Error:    "boom",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if got := out.String(); got == "" || !bytes.Contains([]byte(got), []byte("run_command")) {
		t.Fatalf("unexpected output: %q", got)
	}
	if !bytes.Contains(out.Bytes(), []byte("原因")) || !bytes.Contains(out.Bytes(), []byte("建议")) {
		t.Fatalf("expected failure detail lines, got %q", out.String())
	}
	if !bytes.Contains(out.Bytes(), []byte(messages.TaskToolFailureContinuing())) {
		t.Fatalf("expected continuation hint, got %q", out.String())
	}
}

func TestEventReporterStreamsAssistantResponse(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	reporter.BeginTurn(nil)

	events := []agent.Event{
		{Type: "assistant_stream_start"},
		{Type: "assistant_stream_delta", Content: "你好"},
		{Type: "assistant_stream_delta", Content: "，世界"},
		{Type: "assistant_stream_end"},
	}
	for _, event := range events {
		if err := reporter.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}
	reporter.EndTurn()

	got := out.String()
	if !bytes.Contains([]byte(got), []byte("Monet")) || !bytes.Contains([]byte(got), []byte("你好，世界")) {
		t.Fatalf("unexpected streamed output: %q", got)
	}
	if !reporter.StreamedAssistant() {
		t.Fatal("expected streamed assistant state")
	}
}

func TestEventReporterPrintsTurnFailures(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:  "turn_error",
		Error: "maximum step count exceeded (8)",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if !bytes.Contains(out.Bytes(), []byte("本轮执行失败")) || !bytes.Contains(out.Bytes(), []byte("缩小任务")) {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestEventReporterSkipsCancelledTurnFailure(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:  "turn_error",
		Error: context.Canceled.Error(),
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if out.Len() != 0 {
		t.Fatalf("expected cancelled turn to stay quiet, got %q", out.String())
	}
}

func TestEventReporterUsesAnimatorForToolCalls(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	animator := NewStatusAnimator(&out, Theme{})
	reporter.SetAnimator(animator)
	reporter.BeginTurn(nil)
	defer reporter.EndTurn()

	if err := reporter.WriteEvent(agent.Event{
		Type:     "tool_call",
		ToolName: "apply_patch",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	time.Sleep(20 * time.Millisecond)
	animator.Stop()

	if bytes.Contains(out.Bytes(), []byte("正在执行工具: apply_patch\n")) {
		t.Fatalf("expected animated single-line status instead of static line, got %q", out.String())
	}
}

func TestEventReporterPrintsPlanEvents(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	events := []agent.Event{
		{Type: "plan_created", Content: "1. 检查仓库\n2. 修改代码"},
		{Type: "plan_step_started", PlanIndex: 1, PlanTotal: 2, Content: "检查仓库"},
		{Type: "plan_step_completed", PlanIndex: 1, PlanTotal: 2, Content: "检查仓库"},
	}

	for _, event := range events {
		if err := reporter.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}

	rendered := out.String()
	for _, want := range []string{"执行计划", "1. 检查仓库", "计划步骤 1/2 进行中", "计划步骤 1/2 已完成"} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestEventReporterPrintsDelegateLifecycle(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	events := []agent.Event{
		{Type: "delegate_started", Content: "检查仓库结构"},
		{Type: "delegate_failed", Content: "检查仓库结构", Error: "provider timeout"},
		{Type: "tool_result", ToolName: "delegate_read_only", Error: "read-only delegate failed: provider timeout"},
		{Type: "delegate_completed", Content: "Sub-agent summary:\n仓库主要有 cmd/ 和 internal/。"},
	}

	for _, event := range events {
		if err := reporter.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}

	rendered := out.String()
	if !bytes.Contains([]byte(rendered), []byte("只读子任务")) {
		t.Fatalf("expected delegate lifecycle output, got %q", rendered)
	}
	if !bytes.Contains([]byte(rendered), []byte(messages.StatusRuntimeError("provider timeout"))) {
		t.Fatalf("expected delegate failure reason, got %q", rendered)
	}
	if !bytes.Contains([]byte(rendered), []byte("已完成")) {
		t.Fatalf("expected delegate completion output, got %q", rendered)
	}
	if bytes.Contains([]byte(rendered), []byte(messages.ToolFailed("delegate_read_only"))) {
		t.Fatalf("expected delegate tool failure to be deduplicated, got %q", rendered)
	}
}

func TestEventReporterPrintsDelegateCancelledWithoutToolFailure(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	events := []agent.Event{
		{Type: "delegate_started", Content: "检查仓库结构"},
		{Type: "delegate_cancelled", Content: "检查仓库结构"},
		{Type: "tool_result", ToolName: "delegate_read_only", Error: context.Canceled.Error()},
	}

	for _, event := range events {
		if err := reporter.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}

	rendered := out.String()
	if !bytes.Contains([]byte(rendered), []byte(messages.DelegateCancelled("检查仓库结构"))) {
		t.Fatalf("expected delegate cancelled output, got %q", rendered)
	}
	if bytes.Contains([]byte(rendered), []byte(messages.ToolFailed("delegate_read_only"))) {
		t.Fatalf("expected cancelled delegate to suppress generic tool failure, got %q", rendered)
	}
}
