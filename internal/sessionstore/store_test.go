package sessionstore

import (
	"os"
	"path/filepath"
	"testing"

	"monet/internal/agent"
	"monet/internal/contextmgr"
	"monet/internal/skills"
)

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	want := PersistedSession{
		Session: agent.SessionState{
			SystemAdditionOrder: []string{"conversation_summary"},
			SystemAdditions: map[string]string{
				"conversation_summary": "summary",
			},
			TaskBrief: &agent.TaskBrief{
				Objective:   "修复恢复流程",
				Constraints: []string{"保持交互简单"},
				Decisions:   []string{"日志格式选哪个？ => JSONL"},
				Progress:    []string{"1. 保存运行中 checkpoint"},
				NextStep:    "2/2 恢复当前任务",
			},
			LastContextReport: &contextmgr.Report{
				Stage:                contextmgr.WaterlineCompacting,
				OriginalMessages:     18,
				FinalMessages:        12,
				SummaryLines:         9,
				TrimmedToolOutputs:   2,
				FoldedToolRounds:     1,
				DeduplicatedFailures: 3,
			},
			PendingPlan: &agent.ExecutionPlan{
				Raw: "1. Inspect repo\n2. Apply fix",
				Steps: []agent.ExecutionPlanStep{
					{Title: "Inspect repo", Status: "completed"},
					{Title: "Apply fix", Status: "pending"},
				},
			},
		},
		ActiveSkills: []string{"backend-review"},
		Runtime: RuntimeState{
			RecoverablePrompt:    "继续修复测试",
			DeferredQueuedPrompt: "补充文档",
			RecoverablePlan: &agent.ExecutionPlan{
				Raw: "1. 修复测试\n2. 更新文档",
				Steps: []agent.ExecutionPlanStep{
					{Title: "修复测试", Status: "completed"},
					{Title: "更新文档", Status: "pending"},
				},
			},
			TaskBrief: &agent.TaskBrief{
				Objective:   "修复测试并更新文档",
				Constraints: []string{"保持交互简单"},
				NextStep:    "2/2 更新文档",
			},
			RecoveryPreference: "continue",
		},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("save session: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(got.ActiveSkills) != 1 || got.ActiveSkills[0] != "backend-review" {
		t.Fatalf("unexpected active skills: %+v", got.ActiveSkills)
	}
	if got.Session.SystemAdditions["conversation_summary"] != "summary" {
		t.Fatalf("unexpected system additions: %+v", got.Session.SystemAdditions)
	}
	if got.Session.TaskBrief == nil || got.Session.TaskBrief.Objective != "修复恢复流程" {
		t.Fatalf("unexpected task brief: %+v", got.Session.TaskBrief)
	}
	if len(got.Session.TaskBrief.Decisions) != 1 || got.Session.TaskBrief.Decisions[0] != "日志格式选哪个？ => JSONL" {
		t.Fatalf("unexpected task brief decisions: %+v", got.Session.TaskBrief)
	}
	if got.Session.LastContextReport == nil || got.Session.LastContextReport.FoldedToolRounds != 1 {
		t.Fatalf("unexpected context report: %+v", got.Session.LastContextReport)
	}
	if got.Session.PendingPlan == nil || len(got.Session.PendingPlan.Steps) != 2 {
		t.Fatalf("unexpected pending plan: %+v", got.Session.PendingPlan)
	}
	if got.Runtime.RecoverablePrompt != "继续修复测试" || got.Runtime.DeferredQueuedPrompt != "补充文档" {
		t.Fatalf("unexpected runtime state: %+v", got.Runtime)
	}
	if got.Runtime.RecoverablePlan == nil || len(got.Runtime.RecoverablePlan.Steps) != 2 {
		t.Fatalf("unexpected recoverable plan: %+v", got.Runtime.RecoverablePlan)
	}
	if got.Runtime.TaskBrief == nil || got.Runtime.TaskBrief.Objective != "修复测试并更新文档" {
		t.Fatalf("unexpected runtime task brief: %+v", got.Runtime.TaskBrief)
	}
	if got.Runtime.RecoveryPreference != "continue" {
		t.Fatalf("unexpected recovery preference: %+v", got.Runtime)
	}
}

func TestPrepareInitialSessionRestoresPersistedSkillsAndMergesExplicitOnes(t *testing.T) {
	skillsRoot := t.TempDir()
	mustWriteSkillFile(t, skillsRoot, "backend-review", "# Backend Review\n\nReview backend changes carefully.")
	mustWriteSkillFile(t, skillsRoot, "frontend-review", "# Frontend Review\n\nReview frontend changes carefully.")

	sessionFile := filepath.Join(t.TempDir(), "session.json")
	if err := Save(sessionFile, PersistedSession{
		ActiveSkills: []string{"backend-review"},
	}); err != nil {
		t.Fatalf("save session: %v", err)
	}

	store := skills.NewStore(skillsRoot)
	explicit, err := loadNamedSkillsForTest(store, []string{"frontend-review"})
	if err != nil {
		t.Fatalf("load explicit skills: %v", err)
	}

	runner := agent.New(agent.Config{})
	_, activeSkills, runtime, err := PrepareInitialSession(runner, store, explicit, sessionFile, true)
	if err != nil {
		t.Fatalf("prepare initial session: %v", err)
	}
	if len(activeSkills) != 2 {
		t.Fatalf("expected merged skills, got %d", len(activeSkills))
	}
	if activeSkills[0].Name != "backend-review" || activeSkills[1].Name != "frontend-review" {
		t.Fatalf("unexpected merged skills: %+v", activeSkills)
	}
	if runtime != (RuntimeState{}) {
		t.Fatalf("expected empty runtime, got %+v", runtime)
	}
}

func TestResolvePathResolvesRelativeToWorkspace(t *testing.T) {
	workspace := t.TempDir()
	got := ResolvePath(workspace, "state/session.json")
	want := filepath.Join(workspace, "state/session.json")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestPrepareInitialSessionRequiresSessionFileForResume(t *testing.T) {
	runner := agent.New(agent.Config{})
	_, _, _, err := PrepareInitialSession(runner, nil, nil, "", true)
	if err == nil {
		t.Fatal("expected resume without session file to fail")
	}
}

func TestSaveRuntimeUpdatesOnlyRuntimeSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	if err := Save(path, PersistedSession{
		Session: agent.SessionState{
			SystemAdditions: map[string]string{"skills": "## skill"},
		},
		ActiveSkills: []string{"backend-review"},
	}); err != nil {
		t.Fatalf("save session: %v", err)
	}

	runtime := RuntimeState{
		RecoverablePrompt: "继续执行",
		TaskBrief: &agent.TaskBrief{
			Objective: "继续执行当前任务",
		},
		RecoveryPreference: "retry",
	}
	if err := SaveRuntime(path, runtime); err != nil {
		t.Fatalf("save runtime: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if got.Runtime.RecoverablePrompt != "继续执行" {
		t.Fatalf("unexpected runtime state: %+v", got.Runtime)
	}
	if got.Runtime.TaskBrief == nil || got.Runtime.TaskBrief.Objective != "继续执行当前任务" {
		t.Fatalf("unexpected runtime task brief: %+v", got.Runtime.TaskBrief)
	}
	if got.Runtime.RecoveryPreference != "retry" {
		t.Fatalf("unexpected recovery preference: %+v", got.Runtime)
	}
	if got.Session.SystemAdditions["skills"] != "## skill" || len(got.ActiveSkills) != 1 {
		t.Fatalf("session data should be preserved, got %+v", got)
	}
}

func TestSaveCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "session.json")
	if err := Save(path, PersistedSession{}); err != nil {
		t.Fatalf("save session: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stat session file: %v", err)
	}
}

func mustWriteSkillFile(t *testing.T, root, name, content string) {
	t.Helper()

	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir skill dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write skill file: %v", err)
	}
}

func loadNamedSkillsForTest(store *skills.Store, names []string) ([]skills.Skill, error) {
	if len(names) == 0 {
		return nil, nil
	}

	var out []skills.Skill
	for _, name := range names {
		skill, err := store.Load(name)
		if err != nil {
			return nil, err
		}
		out = append(out, skill)
	}
	return out, nil
}
