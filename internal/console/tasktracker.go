package console

import (
	"strings"
	"sync"

	"monet/internal/agent"
)

type TaskSnapshot struct {
	Active      bool
	Phase       string
	ToolName    string
	Plan        string
	CurrentStep string
	PlanIndex   int
	PlanTotal   int
	LastError   string
}

type TaskTracker struct {
	mu       sync.Mutex
	snapshot TaskSnapshot
}

// TaskTracker converts the agent event stream into a compact "what is happening
// right now" snapshot for the interactive /status command.
func NewTaskTracker() *TaskTracker {
	return &TaskTracker{}
}

func (t *TaskTracker) Snapshot() TaskSnapshot {
	if t == nil {
		return TaskSnapshot{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshot
}

func (t *TaskTracker) WriteEvent(event agent.Event) error {
	if t == nil {
		return nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	// Keep the projection deliberately lossy: the interactive status view only
	// needs the latest visible step/tool/plan, not the full event history.
	switch event.Type {
	case "user_turn":
		t.snapshot = TaskSnapshot{
			Active: true,
			Phase:  "model",
		}
	case "plan_created":
		t.snapshot.Active = true
		t.snapshot.Phase = "planning"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = ""
		t.snapshot.PlanIndex = 0
		t.snapshot.PlanTotal = 0
		t.snapshot.LastError = ""
		t.snapshot.Plan = firstNonEmpty(event.Plan, event.Content)
	case "plan_step_started":
		t.snapshot.Active = true
		t.snapshot.Phase = "plan_step"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = event.Content
		t.snapshot.PlanIndex = event.PlanIndex
		t.snapshot.PlanTotal = event.PlanTotal
		t.snapshot.LastError = ""
		if plan := strings.TrimSpace(event.Plan); plan != "" {
			t.snapshot.Plan = plan
		}
	case "plan_step_completed":
		t.snapshot.Active = true
		t.snapshot.Phase = "plan_step"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = event.Content
		t.snapshot.PlanIndex = event.PlanIndex
		t.snapshot.PlanTotal = event.PlanTotal
		t.snapshot.LastError = ""
		if plan := strings.TrimSpace(event.Plan); plan != "" {
			t.snapshot.Plan = plan
		}
	case "tool_call":
		t.snapshot.Active = true
		t.snapshot.Phase = "tool"
		t.snapshot.ToolName = event.ToolName
		t.snapshot.LastError = ""
	case "model_response":
		t.snapshot.Active = true
		t.snapshot.Phase = "model"
		t.snapshot.ToolName = ""
		t.snapshot.LastError = ""
	case "assistant_stream_start", "assistant_stream_delta":
		t.snapshot.Active = true
		t.snapshot.Phase = "assistant"
		t.snapshot.ToolName = ""
		t.snapshot.LastError = ""
	case "turn_error":
		t.snapshot.Active = false
		t.snapshot.Phase = "error"
		t.snapshot.ToolName = ""
		t.snapshot.LastError = event.Error
	case "assistant_response":
		t.snapshot.Active = true
		t.snapshot.Phase = "assistant"
		t.snapshot.ToolName = ""
		t.snapshot.LastError = ""
	case "turn_complete":
		t.snapshot = TaskSnapshot{}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}
