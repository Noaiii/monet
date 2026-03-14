package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Skill struct {
	Name        string
	Path        string
	Description string
	Prompt      string
	Resources   []string
}

type Store struct {
	root string
}

func NewStore(root string) *Store {
	return &Store{root: root}
}

func (s *Store) List() ([]Skill, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read skills dir: %w", err)
	}

	var out []Skill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skill, err := s.Load(entry.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, skill)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *Store) Load(name string) (Skill, error) {
	if strings.TrimSpace(name) == "" {
		return Skill{}, fmt.Errorf("skill name is empty")
	}
	if strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return Skill{}, fmt.Errorf("invalid skill name %q", name)
	}

	skillDir := filepath.Join(s.root, name)
	docPath := filepath.Join(skillDir, "SKILL.md")
	content, err := os.ReadFile(docPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Skill{}, fmt.Errorf("skill %q does not exist", name)
		}
		return Skill{}, fmt.Errorf("read skill %q: %w", name, err)
	}

	prompt := strings.TrimSpace(string(content))
	if prompt == "" {
		return Skill{}, fmt.Errorf("skill %q has an empty SKILL.md", name)
	}

	description := extractDescription(prompt)
	resources, err := listSkillResources(skillDir)
	if err != nil {
		return Skill{}, fmt.Errorf("list skill %q resources: %w", name, err)
	}
	return Skill{
		Name:        name,
		Path:        docPath,
		Description: description,
		Prompt:      prompt,
		Resources:   resources,
	}, nil
}

func BuildPrompt(skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}

	var sections []string
	sections = append(sections, "Activated skills are listed below. Follow them when relevant, but do not bypass tool, workspace, or approval constraints.")
	for _, skill := range skills {
		section := "## Skill: " + skill.Name + "\n"
		section += "Path: " + filepath.ToSlash(skill.Path) + "\n"
		if skill.Description != "" {
			section += "Summary: " + skill.Description + "\n"
		}
		if len(skill.Resources) > 0 {
			section += "Resources:\n"
			for _, resource := range skill.Resources {
				section += "- " + filepath.ToSlash(resource) + "\n"
			}
		}
		section += "\n" + skill.Prompt
		sections = append(sections, strings.TrimSpace(section))
	}
	return strings.Join(sections, "\n\n")
}

func extractDescription(prompt string) string {
	lines := strings.Split(strings.ReplaceAll(prompt, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if trimmed == "" {
				continue
			}
		}
		return trimmed
	}
	return ""
}

func listSkillResources(skillDir string) ([]string, error) {
	var out []string
	for _, section := range []string{"references", "scripts", "assets"} {
		base := filepath.Join(skillDir, section)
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
			out = append(out, rel)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}
