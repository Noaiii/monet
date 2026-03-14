package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListSkillResourcesListsFiles(t *testing.T) {
	skillsRoot := t.TempDir()
	writeSkillFile(t, skillsRoot, "backend-review", "SKILL.md", "# Backend Review")
	writeSkillFile(t, skillsRoot, "backend-review", "references/api.md", "api docs")
	writeSkillFile(t, skillsRoot, "backend-review", "scripts/check.sh", "echo ok")

	tool := NewListSkillResourcesTool(skillsRoot)
	args, err := json.Marshal(map[string]any{"skill": "backend-review"})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("list skill resources: %v", err)
	}
	if !strings.Contains(out, "references/api.md") || !strings.Contains(out, "scripts/check.sh") {
		t.Fatalf("unexpected output: %s", out)
	}
}

func TestReadSkillResourceReadsAllowedFile(t *testing.T) {
	skillsRoot := t.TempDir()
	writeSkillFile(t, skillsRoot, "backend-review", "references/api.md", "api docs")

	tool := NewReadSkillResourceTool(skillsRoot)
	args, err := json.Marshal(map[string]any{
		"skill": "backend-review",
		"path":  "references/api.md",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("read skill resource: %v", err)
	}
	if out != "api docs" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestReadSkillResourceRejectsEscape(t *testing.T) {
	skillsRoot := t.TempDir()
	writeSkillFile(t, skillsRoot, "backend-review", "references/api.md", "api docs")

	tool := NewReadSkillResourceTool(skillsRoot)
	args, err := json.Marshal(map[string]any{
		"skill": "backend-review",
		"path":  "../secret.txt",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err == nil {
		t.Fatal("expected path escape to fail")
	}
}

func TestReadSkillResourceRejectsDisallowedSection(t *testing.T) {
	skillsRoot := t.TempDir()
	writeSkillFile(t, skillsRoot, "backend-review", "notes.txt", "private")

	tool := NewReadSkillResourceTool(skillsRoot)
	args, err := json.Marshal(map[string]any{
		"skill": "backend-review",
		"path":  "notes.txt",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err == nil {
		t.Fatal("expected disallowed section to fail")
	}
}

func writeSkillFile(t *testing.T, skillsRoot, skillName, relPath, content string) {
	t.Helper()

	path := filepath.Join(skillsRoot, skillName, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}
