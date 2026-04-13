package console

import (
	"strings"
	"testing"

	"monet/internal/agent"
)

func TestTaskTrackerTracksPlanToolAndReset(t *testing.T) {
	tracker := NewTaskTracker()

	events := []agent.Event{
		{Type: "user_turn"},
		{Type: "plan_created", Plan: "1. [ ] 检查仓库\n2. [ ] 修改代码"},
		{Type: "plan_step_started", PlanIndex: 1, PlanTotal: 2, Content: "检查仓库", Plan: "1. [>] 检查仓库\n2. [ ] 修改代码"},
		{Type: "tool_call", ToolName: "read_file"},
		{Type: "model_response"},
		{Type: "turn_complete"},
	}
	for _, event := range events {
		if err := tracker.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}

	if got := tracker.Snapshot(); got.Active || got.Plan != "" || got.ToolName != "" {
		t.Fatalf("expected tracker reset after turn completion, got %+v", got)
	}
}

func TestTaskTrackerKeepsLatestPlanSnapshot(t *testing.T) {
	tracker := NewTaskTracker()

	if err := tracker.WriteEvent(agent.Event{
		Type:      "plan_step_started",
		PlanIndex: 2,
		PlanTotal: 3,
		Content:   "运行测试",
		Plan:      "1. [x] 检查仓库\n2. [>] 运行测试\n3. [ ] 更新文档",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	got := tracker.Snapshot()
	if !got.Active || got.PlanIndex != 2 || got.ToolName != "" {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
	if got.Plan == "" || got.CurrentStep != "运行测试" {
		t.Fatalf("missing plan details: %+v", got)
	}
}

func TestTaskTrackerProjectsVisiblePhase(t *testing.T) {
	tracker := NewTaskTracker()

	events := []agent.Event{
		{Type: "user_turn"},
		{Type: "tool_call", ToolName: "apply_patch"},
		{Type: "delegate_started", Content: "检查仓库结构"},
		{Type: "assistant_stream_delta", Content: "partial"},
		{Type: "plan_step_started", Content: "实现交互优化", PlanIndex: 1, PlanTotal: 2},
	}

	wantPhases := []string{"model", "tool", "delegate", "assistant", "plan_step"}
	for index, event := range events {
		if err := tracker.WriteEvent(event); err != nil {
			t.Fatalf("write event %d: %v", index, err)
		}
		if got := tracker.Snapshot().Phase; got != wantPhases[index] {
			t.Fatalf("event %d produced phase %q, want %q", index, got, wantPhases[index])
		}
	}
}

func TestTaskTrackerCheckpointHookRunsForPlanEvents(t *testing.T) {
	tracker := NewTaskTracker()
	var checkpointed []string
	tracker.SetCheckpointHook(func(event agent.Event) {
		checkpointed = append(checkpointed, event.Type)
	})

	for _, event := range []agent.Event{
		{Type: "user_turn"},
		{Type: "plan_created"},
		{Type: "tool_call"},
		{Type: "tool_result", ToolName: "read_file"},
		{Type: "tool_result", ToolName: "ask_user_input"},
		{Type: "delegate_completed", Content: "子任务摘要"},
		{Type: "plan_step_completed"},
		{Type: "turn_error"},
	} {
		if err := tracker.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}

	got := strings.Join(checkpointed, ",")
	if got != "plan_created,tool_result,delegate_completed,plan_step_completed,turn_error" {
		t.Fatalf("unexpected checkpoint events: %q", got)
	}
}

func TestTaskTrackerShowsCurrentDelegateTask(t *testing.T) {
	tracker := NewTaskTracker()
	if err := tracker.WriteEvent(agent.Event{Type: "delegate_started", Content: "检查仓库结构"}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	got := tracker.Snapshot()
	if got.Phase != "delegate" || got.CurrentStep != "检查仓库结构" {
		t.Fatalf("unexpected delegate snapshot: %+v", got)
	}
}

func TestTaskTrackerKeepsDelegatePhaseAfterCancellation(t *testing.T) {
	tracker := NewTaskTracker()
	if err := tracker.WriteEvent(agent.Event{Type: "delegate_cancelled", Content: "检查仓库结构"}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	got := tracker.Snapshot()
	if got.Phase != "delegate" || got.CurrentStep != "检查仓库结构" || got.LastError != "" {
		t.Fatalf("unexpected cancelled delegate snapshot: %+v", got)
	}
}

func TestTaskTrackerKeepsLatestToolFailure(t *testing.T) {
	tracker := NewTaskTracker()
	if err := tracker.WriteEvent(agent.Event{Type: "tool_call", ToolName: "read_file"}); err != nil {
		t.Fatalf("write event: %v", err)
	}
	if err := tracker.WriteEvent(agent.Event{Type: "tool_result", ToolName: "read_file", Error: "permission denied"}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	got := tracker.Snapshot()
	if got.Phase != "tool" || got.ToolName != "read_file" || got.LastError != "permission denied" {
		t.Fatalf("unexpected tool failure snapshot: %+v", got)
	}
}
