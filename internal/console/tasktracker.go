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
	mu             sync.Mutex
	snapshot       TaskSnapshot
	checkpointHook func(agent.Event)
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

// SetCheckpointHook registers a best-effort callback for long-task recovery
// checkpoints such as plan creation, step completion, and turn failure.
func (t *TaskTracker) SetCheckpointHook(hook func(agent.Event)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.checkpointHook = hook
}

func (t *TaskTracker) WriteEvent(event agent.Event) error {
	if t == nil {
		return nil
	}

	t.mu.Lock()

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
	case "delegate_started":
		t.snapshot.Active = true
		t.snapshot.Phase = "delegate"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = event.Content
		t.snapshot.LastError = ""
	case "delegate_completed":
		t.snapshot.Active = true
		t.snapshot.Phase = "model"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = ""
		t.snapshot.LastError = ""
	case "delegate_failed":
		t.snapshot.Active = true
		t.snapshot.Phase = "delegate"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = event.Content
		t.snapshot.LastError = event.Error
	case "delegate_cancelled":
		t.snapshot.Active = true
		t.snapshot.Phase = "delegate"
		t.snapshot.ToolName = ""
		t.snapshot.CurrentStep = event.Content
		t.snapshot.LastError = ""
	case "tool_call":
		t.snapshot.Active = true
		t.snapshot.Phase = "tool"
		t.snapshot.ToolName = event.ToolName
		t.snapshot.LastError = ""
	case "tool_result":
		if strings.TrimSpace(event.Error) == "" {
			break
		}
		t.snapshot.Active = true
		t.snapshot.Phase = "tool"
		t.snapshot.ToolName = event.ToolName
		t.snapshot.LastError = event.Error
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
	hook := t.checkpointHook
	shouldCheckpoint := shouldCheckpointEvent(event)
	t.mu.Unlock()
	if hook != nil && shouldCheckpoint {
		hook(event)
	}
	return nil
}

func shouldCheckpointEvent(event agent.Event) bool {
	switch event.Type {
	case "plan_created", "plan_step_started", "plan_step_completed", "delegate_completed", "delegate_failed", "turn_error":
		return true
	case "tool_result":
		return strings.TrimSpace(event.Error) == "" && shouldCheckpointToolResult(event.ToolName)
	default:
		return false
	}
}

func shouldCheckpointToolResult(toolName string) bool {
	switch strings.TrimSpace(toolName) {
	case "ask_user_input", "ask_user_choice":
		return true
	default:
		return false
	}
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
