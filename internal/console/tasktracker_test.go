package console

import (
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
