package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"monet/internal/llm"
)

const (
	maxTaskBriefItems      = 4
	maxTaskBriefEntryRunes = 160
)

// TaskBrief keeps a compact, durable view of the current long-running task so
// the agent can stay aligned even after message compaction or session restore.
type TaskBrief struct {
	Objective   string   `json:"objective,omitempty"`
	Constraints []string `json:"constraints,omitempty"`
	Decisions   []string `json:"decisions,omitempty"`
	Progress    []string `json:"progress,omitempty"`
	Risks       []string `json:"risks,omitempty"`
	NextStep    string   `json:"next_step,omitempty"`
}

func (b *TaskBrief) prime(prompt string, hasPendingPlan bool, intent planIntent) {
	prompt = normalizeTaskBriefText(prompt)
	if prompt == "" {
		return
	}

	if !hasPendingPlan {
		b.Objective = prompt
		b.Constraints = nil
		b.Decisions = nil
		b.Progress = nil
		b.Risks = nil
		b.NextStep = ""
		return
	}

	if intent.executeExisting && wantsExecutePendingPlan(normalizePlanText(prompt)) {
		return
	}

	if b.Objective == "" {
		b.Objective = prompt
		return
	}

	if prompt != b.Objective {
		b.Constraints = appendTaskBriefItem(b.Constraints, prompt)
	}
}

func (b *TaskBrief) syncPlan(plan *ExecutionPlan) {
	if b == nil {
		return
	}
	if plan == nil {
		b.NextStep = ""
		return
	}

	var progress []string
	nextStep := ""
	for index, step := range plan.Steps {
		title := normalizeTaskBriefText(step.Title)
		if title == "" {
			continue
		}

		switch step.Status {
		case planStatusCompleted:
			progress = appendTaskBriefItem(progress, formatTaskBriefProgress(index, title, step.Summary))
		case planStatusSkipped:
			progress = appendTaskBriefItem(progress, fmt.Sprintf("%d. %s (skipped)", index+1, title))
		}

		if nextStep == "" && (step.Status == planStatusInProgress || step.Status == planStatusPending || step.Status == planStatusFailed) {
			nextStep = fmt.Sprintf("%d/%d %s", index+1, len(plan.Steps), title)
		}
	}

	b.Progress = progress
	b.NextStep = clipTaskBriefText(nextStep)
}

func (b *TaskBrief) recordFailure(err error) {
	if b == nil || err == nil {
		return
	}
	b.Risks = []string{clipTaskBriefText(err.Error())}
}

func (b *TaskBrief) clearRisks() {
	if b == nil {
		return
	}
	b.Risks = nil
}

func (b *TaskBrief) recordDecision(note string) {
	if b == nil {
		return
	}
	b.Decisions = appendTaskBriefItem(b.Decisions, note)
}

func (b *TaskBrief) recordProgress(note string) {
	if b == nil {
		return
	}
	b.Progress = appendTaskBriefItem(b.Progress, note)
}

func (b *TaskBrief) render() string {
	if b == nil {
		return ""
	}

	var lines []string
	if b.Objective != "" {
		lines = append(lines, "Objective: "+b.Objective)
	}
	if len(b.Constraints) > 0 {
		lines = append(lines, "Constraints:")
		for _, item := range b.Constraints {
			lines = append(lines, "- "+item)
		}
	}
	if len(b.Decisions) > 0 {
		lines = append(lines, "Decisions:")
		for _, item := range b.Decisions {
			lines = append(lines, "- "+item)
		}
	}
	if len(b.Progress) > 0 {
		lines = append(lines, "Progress:")
		for _, item := range b.Progress {
			lines = append(lines, "- "+item)
		}
	}
	if len(b.Risks) > 0 {
		lines = append(lines, "Open risks:")
		for _, item := range b.Risks {
			lines = append(lines, "- "+item)
		}
	}
	if b.NextStep != "" {
		lines = append(lines, "Next step: "+b.NextStep)
	}
	if len(lines) == 0 {
		return ""
	}

	return strings.Join([]string{
		"Active task brief:",
		strings.Join(lines, "\n"),
		"Treat this brief as durable context when earlier history has been compacted. Newer user instructions override stale items.",
	}, "\n")
}

func cloneTaskBrief(brief *TaskBrief) *TaskBrief {
	if brief == nil {
		return nil
	}

	return &TaskBrief{
		Objective:   brief.Objective,
		Constraints: append([]string(nil), brief.Constraints...),
		Decisions:   append([]string(nil), brief.Decisions...),
		Progress:    append([]string(nil), brief.Progress...),
		Risks:       append([]string(nil), brief.Risks...),
		NextStep:    brief.NextStep,
	}
}

func ensureTaskBrief(brief **TaskBrief) *TaskBrief {
	if *brief == nil {
		*brief = &TaskBrief{}
	}
	return *brief
}

func appendTaskBriefItem(items []string, value string) []string {
	value = clipTaskBriefText(value)
	if value == "" {
		return items
	}
	for _, existing := range items {
		if existing == value {
			return items
		}
	}
	items = append(items, value)
	if len(items) > maxTaskBriefItems {
		items = items[len(items)-maxTaskBriefItems:]
	}
	return items
}

func formatTaskBriefProgress(index int, title string, summary string) string {
	line := fmt.Sprintf("%d. %s", index+1, title)
	summary = normalizeTaskBriefText(summary)
	if summary == "" {
		return line
	}
	return clipTaskBriefText(line + " - " + summary)
}

func normalizeTaskBriefText(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))), " ")
}

func clipTaskBriefText(text string) string {
	text = normalizeTaskBriefText(text)
	if text == "" {
		return ""
	}

	runes := []rune(text)
	if len(runes) <= maxTaskBriefEntryRunes {
		return text
	}
	return string(runes[:maxTaskBriefEntryRunes]) + "..."
}

func appendTaskBriefMemoryFromTool(brief **TaskBrief, call llm.ToolCall, output string) {
	switch call.Name {
	case "ask_user_input":
		constraint := taskBriefConstraintFromTool(call, output)
		if constraint == "" {
			return
		}
		current := ensureTaskBrief(brief)
		current.Constraints = appendTaskBriefItem(current.Constraints, constraint)
	case "ask_user_choice":
		decision := taskBriefDecisionFromTool(call, output)
		if decision == "" {
			return
		}
		current := ensureTaskBrief(brief)
		current.Decisions = appendTaskBriefItem(current.Decisions, decision)
	}
}

func taskBriefConstraintFromTool(call llm.ToolCall, output string) string {
	switch call.Name {
	case "ask_user_input":
		var args struct {
			Prompt string `json:"prompt"`
		}
		var result struct {
			Answer string `json:"answer"`
		}
		if json.Unmarshal(call.Arguments, &args) != nil || json.Unmarshal([]byte(output), &result) != nil {
			return ""
		}
		return formatToolConstraint(args.Prompt, result.Answer)
	default:
		return ""
	}
}

func taskBriefDecisionFromTool(call llm.ToolCall, output string) string {
	if call.Name != "ask_user_choice" {
		return ""
	}

	var args struct {
		Prompt string `json:"prompt"`
	}
	var result struct {
		SelectedLabel       string `json:"selected_label"`
		SelectedDescription string `json:"selected_description"`
		SelectedID          string `json:"selected_id"`
	}
	if json.Unmarshal(call.Arguments, &args) != nil || json.Unmarshal([]byte(output), &result) != nil {
		return ""
	}

	answer := result.SelectedLabel
	if strings.TrimSpace(answer) == "" {
		answer = result.SelectedID
	}
	if detail := normalizeTaskBriefText(result.SelectedDescription); detail != "" {
		answer = strings.TrimSpace(answer + " - " + detail)
	}
	return formatToolConstraint(args.Prompt, answer)
}

func formatToolConstraint(prompt string, answer string) string {
	answer = normalizeTaskBriefText(answer)
	if answer == "" {
		return ""
	}

	prompt = normalizeTaskBriefText(prompt)
	if prompt == "" {
		return clipTaskBriefText(answer)
	}
	return clipTaskBriefText(prompt + " => " + answer)
}
