package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"monet/internal/llm"
)

type listSkillResourcesTool struct {
	skillsRoot string
}

func NewListSkillResourcesTool(skillsRoot string) Tool {
	return &listSkillResourcesTool{skillsRoot: skillsRoot}
}

func (t *listSkillResourcesTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "list_skill_resources",
		Description: "List reference, script, and asset files for a local skill.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"skill": map[string]any{
					"type":        "string",
					"description": "Skill name.",
				},
				"section": map[string]any{
					"type":        "string",
					"description": "Optional section to filter: references, scripts, or assets.",
				},
			},
			"required": []string{"skill"},
		},
	}
}

func (t *listSkillResourcesTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Skill   string `json:"skill"`
		Section string `json:"section"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	skillDir, err := resolveSkillDir(t.skillsRoot, input.Skill)
	if err != nil {
		return "", err
	}

	resources, err := listSkillResourcePaths(skillDir, input.Section)
	if err != nil {
		return "", err
	}
	if len(resources) == 0 {
		return "no skill resources", nil
	}
	return strings.Join(resources, "\n"), nil
}

type readSkillResourceTool struct {
	skillsRoot string
}

func NewReadSkillResourceTool(skillsRoot string) Tool {
	return &readSkillResourceTool{skillsRoot: skillsRoot}
}

func (t *readSkillResourceTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "read_skill_resource",
		Description: "Read a file from a skill's references, scripts, assets, or SKILL.md.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"skill": map[string]any{
					"type":        "string",
					"description": "Skill name.",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path inside the skill, such as references/api.md or scripts/check.sh.",
				},
				"max_bytes": map[string]any{
					"type":        "integer",
					"description": "Maximum bytes to read. Defaults to 32768.",
				},
			},
			"required": []string{"skill", "path"},
		},
	}
}

func (t *readSkillResourceTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Skill    string `json:"skill"`
		Path     string `json:"path"`
		MaxBytes int    `json:"max_bytes"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	skillDir, err := resolveSkillDir(t.skillsRoot, input.Skill)
	if err != nil {
		return "", err
	}
	target, rel, err := resolveSkillResourcePath(skillDir, input.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", rel)
	}

	maxBytes := input.MaxBytes
	if maxBytes <= 0 || maxBytes > maxReadBytes {
		maxBytes = defaultReadBytes
	}

	file, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer file.Close()

	content, err := io.ReadAll(io.LimitReader(file, int64(maxBytes+1)))
	if err != nil {
		return "", err
	}
	truncated := len(content) > maxBytes
	if truncated {
		content = content[:maxBytes]
	}
	if isBinary(content) {
		return "", fmt.Errorf("%s appears to be binary", rel)
	}

	text := string(content)
	if truncated {
		text += "\n\n[truncated]"
	}
	return text, nil
}

func resolveSkillDir(skillsRoot, skill string) (string, error) {
	skill = strings.TrimSpace(skill)
	if skill == "" {
		return "", fmt.Errorf("skill is required")
	}
	if strings.Contains(skill, "..") || strings.ContainsAny(skill, `/\`) {
		return "", fmt.Errorf("invalid skill name %q", skill)
	}

	skillDir := filepath.Join(skillsRoot, skill)
	info, err := os.Stat(skillDir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("skill %q does not exist", skill)
		}
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill %q is not a directory", skill)
	}
	return skillDir, nil
}

func resolveSkillResourcePath(skillDir, relPath string) (string, string, error) {
	relPath = filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if relPath == "." || relPath == "" {
		return "", "", fmt.Errorf("resource path is required")
	}
	if filepath.IsAbs(relPath) || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || relPath == ".." {
		return "", "", fmt.Errorf("invalid resource path %q", relPath)
	}
	if relPath != "SKILL.md" && !hasAllowedSkillSection(relPath) {
		return "", "", fmt.Errorf("resource path %q must stay under references/, scripts/, or assets/", relPath)
	}

	target := filepath.Join(skillDir, relPath)
	rel, err := filepath.Rel(skillDir, target)
	if err != nil {
		return "", "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("resource path %q escapes the skill directory", relPath)
	}
	return target, filepath.ToSlash(rel), nil
}

func listSkillResourcePaths(skillDir, section string) ([]string, error) {
	sections, err := normalizeSkillSections(section)
	if err != nil {
		return nil, err
	}

	var out []string
	for _, current := range sections {
		base := filepath.Join(skillDir, current)
		if _, err := os.Stat(base); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}

		err := filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(skillDir, path)
			if err != nil {
				return err
			}
			out = append(out, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

func normalizeSkillSections(section string) ([]string, error) {
	section = strings.TrimSpace(section)
	if section == "" {
		return []string{"references", "scripts", "assets"}, nil
	}
	if !hasAllowedSkillSection(section + "/dummy") {
		return nil, fmt.Errorf("unsupported skill section %q", section)
	}
	return []string{section}, nil
}

func hasAllowedSkillSection(path string) bool {
	for _, prefix := range []string{"references/", "scripts/", "assets/"} {
		if strings.HasPrefix(filepath.ToSlash(path), prefix) {
			return true
		}
	}
	return false
}
