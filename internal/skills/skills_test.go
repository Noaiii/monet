package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreListAndLoad(t *testing.T) {
	root := t.TempDir()
	mustWriteSkill(t, root, "backend-review", "# Backend Review\n\nReview backend changes carefully.")
	mustWriteSkill(t, root, "frontend-review", "# Frontend Review\n\nReview UI and UX impact.")
	mustWriteSkillResource(t, root, "backend-review", "references/api.md", "API docs")

	store := NewStore(root)
	got, err := store.List()
	if err != nil {
		t.Fatalf("list skills: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("unexpected skill count: %d", len(got))
	}
	if got[0].Name != "backend-review" || got[1].Name != "frontend-review" {
		t.Fatalf("unexpected skills: %+v", got)
	}

	skill, err := store.Load("backend-review")
	if err != nil {
		t.Fatalf("load skill: %v", err)
	}
	if skill.Description != "Backend Review" {
		t.Fatalf("unexpected description: %q", skill.Description)
	}
	if !strings.Contains(skill.Prompt, "Review backend changes carefully.") {
		t.Fatalf("unexpected prompt: %q", skill.Prompt)
	}
	if len(skill.Resources) != 1 || skill.Resources[0] != filepath.Join("references", "api.md") {
		t.Fatalf("unexpected resources: %+v", skill.Resources)
	}
}

func TestBuildPrompt(t *testing.T) {
	out := BuildPrompt([]Skill{
		{
			Name:        "backend-review",
			Path:        "/tmp/skills/backend-review/SKILL.md",
			Description: "Backend Review",
			Prompt:      "# Backend Review\n\nReview backend changes carefully.",
			Resources:   []string{"references/api.md", "scripts/check.sh"},
		},
	})

	if !strings.Contains(out, "Skill: backend-review") {
		t.Fatalf("missing skill name: %s", out)
	}
	if !strings.Contains(out, "Summary: Backend Review") {
		t.Fatalf("missing skill summary: %s", out)
	}
	if !strings.Contains(out, "Review backend changes carefully.") {
		t.Fatalf("missing skill body: %s", out)
	}
	if !strings.Contains(out, "references/api.md") || !strings.Contains(out, "scripts/check.sh") {
		t.Fatalf("missing resource list: %s", out)
	}
}

func mustWriteSkill(t *testing.T, root, name, content string) {
	t.Helper()

	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir skill: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write skill: %v", err)
	}
}

func mustWriteSkillResource(t *testing.T, root, name, relPath, content string) {
	t.Helper()

	path := filepath.Join(root, name, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir resource dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write resource: %v", err)
	}
}
