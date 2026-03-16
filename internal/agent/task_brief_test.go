package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"monet/internal/llm"
)

func TestSessionIncludesTaskBriefInSystemPrompt(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "done"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	session.PrimeTaskBrief("修复交互输入问题并补测试")

	if _, err := session.RunTurn(context.Background(), "修复交互输入问题并补测试"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	got := client.requests[0].SystemPrompt
	if !strings.Contains(got, "Active task brief:") {
		t.Fatalf("missing task brief in system prompt: %s", got)
	}
	if !strings.Contains(got, "Objective: 修复交互输入问题并补测试") {
		t.Fatalf("missing task objective in system prompt: %s", got)
	}
}

func TestTaskBriefTracksPendingPlanProgressAndConstraints(t *testing.T) {
	session := New(Config{}).NewSession()
	session.PrimeTaskBrief("修复测试并更新文档")
	session.SetPendingPlan(&ExecutionPlan{
		Raw: "1. 检查失败测试\n2. 修复代码\n3. 更新文档",
		Steps: []ExecutionPlanStep{
			{Title: "检查失败测试", Status: planStatusCompleted, Summary: "确认是输入协调问题"},
			{Title: "修复代码", Status: planStatusInProgress},
			{Title: "更新文档", Status: planStatusPending},
		},
	})
	session.PrimeTaskBrief("补上回归测试")
	session.PrimeTaskBrief("按计划执行")

	brief := session.TaskBrief()
	if brief == nil {
		t.Fatal("expected task brief")
	}
	if brief.Objective != "修复测试并更新文档" {
		t.Fatalf("unexpected objective: %+v", brief)
	}
	if len(brief.Constraints) != 1 || brief.Constraints[0] != "补上回归测试" {
		t.Fatalf("unexpected constraints: %+v", brief.Constraints)
	}
	if len(brief.Progress) != 1 || !strings.Contains(brief.Progress[0], "检查失败测试") {
		t.Fatalf("unexpected progress: %+v", brief.Progress)
	}
	if brief.NextStep != "2/3 修复代码" {
		t.Fatalf("unexpected next step: %q", brief.NextStep)
	}

	session.ClearPendingPlan()
	brief = session.TaskBrief()
	if brief.NextStep != "" {
		t.Fatalf("expected next step to be cleared, got %q", brief.NextStep)
	}
	if len(brief.Progress) != 1 {
		t.Fatalf("expected progress to be preserved, got %+v", brief.Progress)
	}
}

func TestTaskBriefPersistsAcrossSnapshotRestore(t *testing.T) {
	runner := New(Config{})
	session := runner.NewSession()
	session.PrimeTaskBrief("实现长任务恢复")
	session.SetPendingPlan(&ExecutionPlan{
		Raw: "1. 保存 checkpoint\n2. 恢复任务",
		Steps: []ExecutionPlanStep{
			{Title: "保存 checkpoint", Status: planStatusCompleted, Summary: "运行中状态可落盘"},
			{Title: "恢复任务", Status: planStatusPending},
		},
	})

	restored := runner.NewSessionFromState(session.Snapshot())
	brief := restored.TaskBrief()
	if brief == nil {
		t.Fatal("expected restored task brief")
	}
	if brief.Objective != "实现长任务恢复" {
		t.Fatalf("unexpected objective: %+v", brief)
	}
	if len(brief.Progress) != 1 || !strings.Contains(brief.Progress[0], "保存 checkpoint") {
		t.Fatalf("unexpected restored progress: %+v", brief.Progress)
	}
	if brief.NextStep != "2/2 恢复任务" {
		t.Fatalf("unexpected restored next step: %q", brief.NextStep)
	}
}

func TestTaskBriefCapturesClarificationsAndChoices(t *testing.T) {
	var brief *TaskBrief

	appendTaskBriefMemoryFromTool(&brief, llm.ToolCall{
		Name:      "ask_user_input",
		Arguments: json.RawMessage(`{"prompt":"页面需要什么风格？"}`),
	}, `{"answer":"科技感蓝色主题"}`)
	appendTaskBriefMemoryFromTool(&brief, llm.ToolCall{
		Name:      "ask_user_choice",
		Arguments: json.RawMessage(`{"prompt":"日志格式选哪个？"}`),
	}, `{"selected_label":"JSONL","selected_description":"便于后续排查和处理"}`)

	if brief == nil {
		t.Fatal("expected task brief memory")
	}
	if len(brief.Constraints) != 1 {
		t.Fatalf("unexpected constraints: %+v", brief.Constraints)
	}
	if brief.Constraints[0] != "页面需要什么风格？ => 科技感蓝色主题" {
		t.Fatalf("unexpected clarification constraint: %q", brief.Constraints[0])
	}
	if len(brief.Decisions) != 1 || !strings.Contains(brief.Decisions[0], "日志格式选哪个？ => JSONL") {
		t.Fatalf("unexpected choice decision: %+v", brief.Decisions)
	}
}

func TestClearTaskRisksKeepsOtherTaskBriefState(t *testing.T) {
	session := New(Config{}).NewSession()
	session.SetTaskBrief(&TaskBrief{
		Objective:   "实现长任务恢复",
		Constraints: []string{"保持交互简单"},
		Decisions:   []string{"日志格式选哪个？ => JSONL"},
		Risks:       []string{"provider timeout"},
		NextStep:    "2/2 恢复任务",
	})

	session.ClearTaskRisks()
	brief := session.TaskBrief()
	if brief == nil {
		t.Fatal("expected task brief")
	}
	if len(brief.Risks) != 0 {
		t.Fatalf("expected risks to be cleared, got %+v", brief.Risks)
	}
	if brief.Objective != "实现长任务恢复" || len(brief.Constraints) != 1 || len(brief.Decisions) != 1 {
		t.Fatalf("expected other task brief fields to stay intact, got %+v", brief)
	}
}

func TestSessionRecordsRecentProgressForSimpleTurn(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "已完成输入协调修复，并补了回归测试。"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "修复输入协调问题"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	brief := session.TaskBrief()
	if brief == nil || len(brief.Progress) != 1 {
		t.Fatalf("expected recent progress, got %+v", brief)
	}
	if brief.Progress[0] != "已完成输入协调修复，并补了回归测试。" {
		t.Fatalf("unexpected progress summary: %+v", brief.Progress)
	}
}

func TestPlanOnlyTurnDoesNotRecordPlanTextAsProgress(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修复问题"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	brief := session.TaskBrief()
	if brief == nil {
		t.Fatal("expected task brief")
	}
	if len(brief.Progress) != 0 {
		t.Fatalf("expected plan-only turn to avoid progress pollution, got %+v", brief.Progress)
	}
	if brief.NextStep == "" {
		t.Fatalf("expected pending plan next step, got %+v", brief)
	}
}
