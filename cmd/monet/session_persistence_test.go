package main

import (
	"os"
	"path/filepath"
	"testing"

	"monet/internal/agent"
	"monet/internal/skills"
)

func TestSavePersistedSessionRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	want := persistedSession{
		Session: agent.SessionState{
			SystemAdditionOrder: []string{"conversation_summary"},
			SystemAdditions: map[string]string{
				"conversation_summary": "summary",
			},
		},
		ActiveSkills: []string{"backend-review"},
	}

	if err := savePersistedSession(path, want); err != nil {
		t.Fatalf("save session: %v", err)
	}

	got, err := loadPersistedSession(path)
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(got.ActiveSkills) != 1 || got.ActiveSkills[0] != "backend-review" {
		t.Fatalf("unexpected active skills: %+v", got.ActiveSkills)
	}
	if got.Session.SystemAdditions["conversation_summary"] != "summary" {
		t.Fatalf("unexpected system additions: %+v", got.Session.SystemAdditions)
	}
}

func TestPrepareInitialSessionRestoresPersistedSkillsAndMergesExplicitOnes(t *testing.T) {
	skillsRoot := t.TempDir()
	mustWriteSkillFile(t, skillsRoot, "backend-review", "# Backend Review\n\nReview backend changes carefully.")
	mustWriteSkillFile(t, skillsRoot, "frontend-review", "# Frontend Review\n\nReview frontend changes carefully.")

	sessionFile := filepath.Join(t.TempDir(), "session.json")
	if err := savePersistedSession(sessionFile, persistedSession{
		ActiveSkills: []string{"backend-review"},
	}); err != nil {
		t.Fatalf("save session: %v", err)
	}

	store := skills.NewStore(skillsRoot)
	explicit, err := loadNamedSkills(store, []string{"frontend-review"})
	if err != nil {
		t.Fatalf("load explicit skills: %v", err)
	}

	runner := agent.New(agent.Config{})
	_, activeSkills, err := prepareInitialSession(runner, store, explicit, sessionFile, true)
	if err != nil {
		t.Fatalf("prepare initial session: %v", err)
	}
	if len(activeSkills) != 2 {
		t.Fatalf("expected merged skills, got %d", len(activeSkills))
	}
	if activeSkills[0].Name != "backend-review" || activeSkills[1].Name != "frontend-review" {
		t.Fatalf("unexpected merged skills: %+v", activeSkills)
	}
}

func TestResolveSessionFileResolvesRelativeToWorkspace(t *testing.T) {
	workspace := t.TempDir()
	got := resolveSessionFile(workspace, "state/session.json")
	want := filepath.Join(workspace, "state/session.json")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestPrepareInitialSessionRequiresSessionFileForResume(t *testing.T) {
	runner := agent.New(agent.Config{})
	_, _, err := prepareInitialSession(runner, nil, nil, "", true)
	if err == nil {
		t.Fatal("expected resume without session file to fail")
	}
}

func TestSavePersistedSessionCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "session.json")
	if err := savePersistedSession(path, persistedSession{}); err != nil {
		t.Fatalf("save session: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stat session file: %v", err)
	}
}
