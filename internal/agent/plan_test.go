package agent

import (
	"strings"
	"testing"
)

func TestDetectPlanIntent(t *testing.T) {
	tests := []struct {
		name           string
		prompt         string
		hasPendingPlan bool
		wantEnabled    bool
		wantPlanOnly   bool
		wantExecute    bool
	}{
		{
			name:         "plan only",
			prompt:       "先给我计划，再开始做",
			wantEnabled:  true,
			wantPlanOnly: true,
		},
		{
			name:        "explicit plan and execute",
			prompt:      "把这个需求拆成计划再执行",
			wantEnabled: true,
		},
		{
			name:        "complex prompt auto plan",
			prompt:      "先检查仓库，然后修改实现，并且补测试，最后总结结果",
			wantEnabled: true,
		},
		{
			name:           "execute pending plan",
			prompt:         "按计划执行",
			hasPendingPlan: true,
			wantEnabled:    true,
			wantExecute:    true,
		},
		{
			name:   "simple prompt",
			prompt: "解释这个函数",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectPlanIntent(tt.prompt, tt.hasPendingPlan)
			if got.enabled != tt.wantEnabled || got.planOnly != tt.wantPlanOnly || got.executeExisting != tt.wantExecute {
				t.Fatalf("unexpected intent: %+v", got)
			}
		})
	}
}

func TestParseExecutionPlan(t *testing.T) {
	plan, err := parseExecutionPlan("1. 检查仓库\n2. 修改代码\n3. 运行测试")
	if err != nil {
		t.Fatalf("parse plan: %v", err)
	}
	if len(plan.Steps) != 3 {
		t.Fatalf("unexpected step count: %d", len(plan.Steps))
	}
	if plan.Steps[0].Title != "检查仓库" || plan.Steps[2].Status != planStatusPending {
		t.Fatalf("unexpected parsed plan: %+v", plan)
	}
}

func TestRenderExecutionPlan(t *testing.T) {
	plan := &ExecutionPlan{
		Steps: []ExecutionPlanStep{
			{Title: "检查仓库", Status: planStatusCompleted},
			{Title: "修改代码", Status: planStatusInProgress},
			{Title: "运行测试", Status: planStatusPending},
			{Title: "补充文档", Status: planStatusSkipped},
		},
	}

	got := RenderExecutionPlan(plan)
	for _, want := range []string{
		"1. [x] 检查仓库",
		"2. [>] 修改代码",
		"3. [ ] 运行测试",
		"4. [-] 补充文档",
	} {
		if !containsLine(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func containsLine(all, want string) bool {
	for _, line := range strings.Split(all, "\n") {
		if line == want {
			return true
		}
	}
	return false
}
