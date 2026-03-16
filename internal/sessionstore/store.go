package sessionstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"monet/internal/agent"
	"monet/internal/skills"
)

type PersistedSession struct {
	Session      agent.SessionState `json:"session"`
	ActiveSkills []string           `json:"active_skills,omitempty"`
	Runtime      RuntimeState       `json:"runtime,omitempty"`
}

// RuntimeState stores interactive recovery hints that should survive crashes
// even while a long-running turn is still in progress.
type RuntimeState struct {
	RecoverablePrompt    string               `json:"recoverable_prompt,omitempty"`
	DeferredQueuedPrompt string               `json:"deferred_queued_prompt,omitempty"`
	RecoverablePlan      *agent.ExecutionPlan `json:"recoverable_plan,omitempty"`
	TaskBrief            *agent.TaskBrief     `json:"task_brief,omitempty"`
	RecoveryPreference   string               `json:"recovery_preference,omitempty"`
}

func ResolvePath(workspaceRoot, configured string) string {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return ""
	}
	if filepath.IsAbs(configured) {
		return configured
	}
	return filepath.Join(workspaceRoot, configured)
}

func Load(path string) (PersistedSession, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return PersistedSession{}, err
	}

	var state PersistedSession
	if err := json.Unmarshal(content, &state); err != nil {
		return PersistedSession{}, fmt.Errorf("decode session file: %w", err)
	}
	return state, nil
}

func Save(path string, state PersistedSession) error {
	return savePersisted(path, state)
}

// SaveRuntime updates only the interactive recovery metadata while keeping the
// last full session snapshot intact.
func SaveRuntime(path string, runtime RuntimeState) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}

	state, err := Load(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load session file: %w", err)
	}
	state.Runtime = runtime
	return savePersisted(path, state)
}

func savePersisted(path string, state PersistedSession) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}

	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session file: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}

	tempPath := path + ".tmp"
	if err := os.WriteFile(tempPath, content, 0o644); err != nil {
		return fmt.Errorf("write session temp file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace session file: %w", err)
	}
	return nil
}

func PrepareInitialSession(runner *agent.Agent, skillStore *skills.Store, explicitSkills []skills.Skill, sessionFile string, resume bool) (*agent.Session, []skills.Skill, RuntimeState, error) {
	session := runner.NewSession()
	activeSkills := append([]skills.Skill(nil), explicitSkills...)

	if !resume {
		return session, activeSkills, RuntimeState{}, nil
	}
	if strings.TrimSpace(sessionFile) == "" {
		return nil, nil, RuntimeState{}, fmt.Errorf("-resume requires -session-file")
	}

	persisted, err := Load(sessionFile)
	if err != nil {
		return nil, nil, RuntimeState{}, fmt.Errorf("load session file: %w", err)
	}

	session = runner.NewSessionFromState(persisted.Session)
	activeSkills = mergeSkillSets(loadExistingSkills(skillStore, persisted.ActiveSkills), activeSkills)
	return session, activeSkills, persisted.Runtime, nil
}

func StateFromSession(session *agent.Session, activeSkills []skills.Skill, runtime RuntimeState) PersistedSession {
	return PersistedSession{
		Session:      session.Snapshot(),
		ActiveSkills: skillNames(activeSkills),
		Runtime:      runtime,
	}
}

func loadExistingSkills(store *skills.Store, names []string) []skills.Skill {
	if store == nil || len(names) == 0 {
		return nil
	}

	var out []skills.Skill
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, ok := seen[name]; ok {
			continue
		}
		skill, err := store.Load(name)
		if err != nil {
			continue
		}
		out = append(out, skill)
		seen[name] = struct{}{}
	}
	return out
}

func mergeSkillSets(saved []skills.Skill, explicit []skills.Skill) []skills.Skill {
	if len(saved) == 0 {
		return append([]skills.Skill(nil), explicit...)
	}

	out := make([]skills.Skill, 0, len(saved)+len(explicit))
	seen := make(map[string]struct{}, len(saved)+len(explicit))
	for _, skill := range saved {
		if _, ok := seen[skill.Name]; ok {
			continue
		}
		out = append(out, skill)
		seen[skill.Name] = struct{}{}
	}
	for _, skill := range explicit {
		if _, ok := seen[skill.Name]; ok {
			continue
		}
		out = append(out, skill)
		seen[skill.Name] = struct{}{}
	}
	return out
}

func skillNames(items []skills.Skill) []string {
	if len(items) == 0 {
		return nil
	}

	out := make([]string, 0, len(items))
	for _, skill := range items {
		out = append(out, skill.Name)
	}
	return out
}
