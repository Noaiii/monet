package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"monet/internal/llm"
)

const (
	planStatusPending    = "pending"
	planStatusInProgress = "in_progress"
	planStatusCompleted  = "completed"
	planStatusFailed     = "failed"
	planStatusSkipped    = "skipped"

	maxPlanSteps = 6
)

var numberedPlanLinePattern = regexp.MustCompile(`^\s*(?:\d+[\.\)]|[-*])\s+(.*)$`)

type ExecutionPlan struct {
	Raw   string              `json:"raw"`
	Steps []ExecutionPlanStep `json:"steps,omitempty"`
}

type ExecutionPlanStep struct {
	Title   string `json:"title"`
	Status  string `json:"status,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type planIntent struct {
	enabled         bool
	planOnly        bool
	explicit        bool
	executeExisting bool
}

type runOptions struct {
	AllowStreaming        bool
	EmitAssistantResponse bool
}

func detectPlanIntent(prompt string, hasPendingPlan bool) planIntent {
	normalized := normalizePlanText(prompt)
	if normalized == "" {
		return planIntent{}
	}

	// Pending-plan execution should stay explicit so a later user turn does not
	// accidentally resume an older plan they only meant to discuss.
	if hasPendingPlan && wantsExecutePendingPlan(normalized) {
		return planIntent{
			enabled:         true,
			explicit:        true,
			executeExisting: true,
		}
	}

	explicitPlan := wantsPlan(normalized)
	if wantsPlanOnly(normalized) {
		return planIntent{
			enabled:  true,
			planOnly: true,
			explicit: true,
		}
	}

	if explicitPlan {
		return planIntent{
			enabled:  true,
			explicit: true,
		}
	}

	if looksComplexEnoughForPlan(normalized) {
		return planIntent{enabled: true}
	}

	return planIntent{}
}

func wantsPlan(text string) bool {
	for _, marker := range []string{
		"计划",
		"拆成",
		"拆解",
		"分步骤",
		"step by step",
		"break down",
		"plan this",
		"make a plan",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func wantsPlanOnly(text string) bool {
	if !wantsPlan(text) {
		return false
	}
	for _, marker := range []string{
		"先给我计划",
		"先出计划",
		"先列计划",
		"只给计划",
		"先不要执行",
		"不要开始执行",
		"only plan",
		"just the plan",
		"show me the plan first",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func wantsExecutePendingPlan(text string) bool {
	for _, marker := range []string{
		"按计划执行",
		"执行计划",
		"继续按计划",
		"继续执行计划",
		"start the plan",
		"execute the plan",
		"continue the plan",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func looksComplexEnoughForPlan(text string) bool {
	if len(text) < 24 {
		return false
	}

	// Auto-planning is intentionally conservative: it should help for obviously
	// multi-step requests without making simple asks feel indirect or sluggish.
	signals := 0
	for _, marker := range []string{
		"\n",
		"然后",
		"并且",
		"同时",
		"最后",
		"接着",
		"以及",
		"再",
		"after that",
		"and then",
		"also",
		"finally",
	} {
		if strings.Contains(text, marker) {
			signals++
		}
	}
	return signals >= 3
}

func normalizePlanText(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(strings.ToLower(text))), " ")
}

func (s *Session) generatePlan(ctx context.Context, messages []llm.Message, systemPrompt string) (*ExecutionPlan, llm.Usage, error) {
	req := llm.Request{
		SystemPrompt: planSystemPrompt(systemPrompt),
		Messages:     messages,
	}
	resp, err := s.agent.client.Create(ctx, req)
	if err != nil {
		return nil, resp.Usage, err
	}
	s.recordEvent(Event{
		Type:  "model_response",
		Turn:  s.turn,
		Usage: usagePtr(resp.Usage),
	})

	plan, err := parseExecutionPlan(resp.Content)
	if err != nil {
		return nil, resp.Usage, err
	}

	s.recordEvent(Event{
		Type:      "plan_created",
		Turn:      s.turn,
		Content:   plan.Raw,
		Plan:      RenderExecutionPlan(plan),
		PlanState: cloneExecutionPlan(plan),
	})
	return plan, resp.Usage, nil
}

func planSystemPrompt(base string) string {
	instruction := strings.TrimSpace(
		"Switch to planning mode for the next response.\n" +
			"Return only a concise numbered execution plan with 2 to 6 steps.\n" +
			"Each line must contain one short step title.\n" +
			"Do not use code fences.\n" +
			"Do not add any prose before or after the list.",
	)
	if strings.TrimSpace(base) == "" {
		return instruction
	}
	return base + "\n\n" + instruction
}

func parseExecutionPlan(raw string) (*ExecutionPlan, error) {
	cleaned := strings.TrimSpace(stripCodeFence(raw))
	if cleaned == "" {
		return nil, fmt.Errorf("planner returned an empty plan")
	}

	var steps []ExecutionPlanStep
	for _, line := range strings.Split(cleaned, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		matches := numberedPlanLinePattern.FindStringSubmatch(line)
		if len(matches) != 2 {
			continue
		}
		title := strings.TrimSpace(matches[1])
		if title == "" {
			continue
		}
		steps = append(steps, ExecutionPlanStep{
			Title:  trimPlanTitle(title),
			Status: planStatusPending,
		})
		if len(steps) == maxPlanSteps {
			break
		}
	}

	if len(steps) == 0 {
		for _, line := range strings.Split(cleaned, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "-*0123456789.) "))
			if line == "" {
				continue
			}
			steps = append(steps, ExecutionPlanStep{
				Title:  trimPlanTitle(line),
				Status: planStatusPending,
			})
			if len(steps) == maxPlanSteps {
				break
			}
		}
	}

	if len(steps) == 0 {
		return nil, fmt.Errorf("planner returned an unreadable plan")
	}

	var rendered []string
	for index, step := range steps {
		rendered = append(rendered, fmt.Sprintf("%d. %s", index+1, step.Title))
	}

	return &ExecutionPlan{
		Raw:   strings.Join(rendered, "\n"),
		Steps: steps,
	}, nil
}

func stripCodeFence(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "```") {
		return raw
	}

	lines := strings.Split(raw, "\n")
	if len(lines) >= 2 && strings.HasPrefix(lines[0], "```") {
		lines = lines[1:]
	}
	if len(lines) >= 1 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func trimPlanTitle(title string) string {
	title = strings.TrimSpace(title)
	title = strings.TrimSuffix(title, ".")
	title = strings.TrimSuffix(title, "。")
	return title
}

func cloneExecutionPlan(plan *ExecutionPlan) *ExecutionPlan {
	if plan == nil {
		return nil
	}

	cloned := &ExecutionPlan{
		Raw: plan.Raw,
	}
	if len(plan.Steps) > 0 {
		cloned.Steps = make([]ExecutionPlanStep, len(plan.Steps))
		copy(cloned.Steps, plan.Steps)
	}
	return cloned
}

func nextPendingPlanStep(plan *ExecutionPlan) int {
	if plan == nil {
		return 0
	}
	for index, step := range plan.Steps {
		if step.Status != planStatusCompleted && step.Status != planStatusSkipped {
			return index
		}
	}
	return len(plan.Steps)
}

func (s *Session) executePlan(ctx context.Context, messages []llm.Message, systemPrompt string, plan *ExecutionPlan) (string, []llm.Message, llm.Usage, error) {
	if plan == nil || len(plan.Steps) == 0 {
		return "", nil, llm.Usage{}, fmt.Errorf("plan is empty")
	}

	totalUsage := llm.Usage{}
	startIndex := nextPendingPlanStep(plan)
	if startIndex >= len(plan.Steps) {
		startIndex = len(plan.Steps)
	}

	for index := startIndex; index < len(plan.Steps); index++ {
		plan.Steps[index].Status = planStatusInProgress
		s.pendingPlan = cloneExecutionPlan(plan)
		s.recordEvent(Event{
			Type:      "plan_step_started",
			Turn:      s.turn,
			PlanIndex: index + 1,
			PlanTotal: len(plan.Steps),
			Content:   plan.Steps[index].Title,
			Plan:      RenderExecutionPlan(plan),
			PlanState: cloneExecutionPlan(plan),
		})

		// Each plan step is executed as its own focused sub-turn so the model can
		// inspect, edit, and verify incrementally instead of attempting the whole
		// task in one opaque jump.
		stepMessages := append(messages, llm.Message{
			Role:    "user",
			Content: stepExecutionPrompt(plan, index),
		})
		stepResult, nextMessages, usage, err := s.runWithMessages(ctx, stepMessages, systemPrompt, runOptions{
			AllowStreaming:        false,
			EmitAssistantResponse: false,
		})
		totalUsage = totalUsage.Add(usage)
		if err != nil {
			plan.Steps[index].Status = planStatusFailed
			plan.Steps[index].Summary = summarizePlanStep(stepResult)
			s.pendingPlan = cloneExecutionPlan(plan)
			return "", nil, totalUsage, fmt.Errorf("plan step %d/%d (%s): %w", index+1, len(plan.Steps), plan.Steps[index].Title, err)
		}

		messages = nextMessages
		plan.Steps[index].Status = planStatusCompleted
		plan.Steps[index].Summary = summarizePlanStep(stepResult)
		s.pendingPlan = cloneExecutionPlan(plan)
		s.recordEvent(Event{
			Type:      "plan_step_completed",
			Turn:      s.turn,
			PlanIndex: index + 1,
			PlanTotal: len(plan.Steps),
			Content:   plan.Steps[index].Title,
			Plan:      RenderExecutionPlan(plan),
			PlanState: cloneExecutionPlan(plan),
		})
	}

	finalMessages := append(messages, llm.Message{
		Role:    "user",
		Content: finalResponsePrompt(plan),
	})
	result, nextMessages, usage, err := s.runWithMessages(ctx, finalMessages, systemPrompt, runOptions{
		AllowStreaming:        s.agent.enableStreaming,
		EmitAssistantResponse: true,
	})
	totalUsage = totalUsage.Add(usage)
	if err != nil {
		s.pendingPlan = cloneExecutionPlan(plan)
		return "", nil, totalUsage, err
	}

	s.pendingPlan = nil
	return result, nextMessages, totalUsage, nil
}

func stepExecutionPrompt(plan *ExecutionPlan, index int) string {
	return strings.TrimSpace(fmt.Sprintf(
		"Execute only step %d/%d of the current plan: %s\n\nCurrent plan:\n%s\n\nKeep the work focused on this step. Use tools if needed. At the end, return a short progress note for this step, not the final answer for the whole task.",
		index+1,
		len(plan.Steps),
		plan.Steps[index].Title,
		plan.Raw,
	))
}

func finalResponsePrompt(plan *ExecutionPlan) string {
	return strings.TrimSpace(
		"The plan steps are complete.\n" +
			"Provide the final answer to the user.\n" +
			"Summarize what was done, mention key verification if any, and keep it concise.",
	)
}

func summarizePlanStep(result string) string {
	result = strings.TrimSpace(result)
	if result == "" {
		return ""
	}
	if len(result) > 120 {
		result = result[:120]
	}
	return result
}

func (s *Session) planProgressSummary() string {
	if s == nil || s.pendingPlan == nil || len(s.pendingPlan.Steps) == 0 {
		return ""
	}

	var completed []string
	for _, step := range s.pendingPlan.Steps {
		if step.Status == planStatusCompleted {
			completed = append(completed, step.Title)
		}
	}
	if len(completed) == 0 {
		return ""
	}
	return strings.Join(completed, ", ")
}

func RenderExecutionPlan(plan *ExecutionPlan) string {
	if plan == nil || len(plan.Steps) == 0 {
		return ""
	}

	var lines []string
	for index, step := range plan.Steps {
		lines = append(lines, fmt.Sprintf("%d. [%s] %s", index+1, planStatusMarker(step.Status), step.Title))
	}
	return strings.Join(lines, "\n")
}

func planStatusMarker(status string) string {
	switch status {
	case planStatusCompleted:
		return "x"
	case planStatusInProgress:
		return ">"
	case planStatusSkipped:
		return "-"
	case planStatusFailed:
		return "!"
	default:
		return " "
	}
}
