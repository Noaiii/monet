package console

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"monet/internal/agent"
	"monet/internal/i18n"
)

type EventReporter struct {
	mu       sync.Mutex
	out      io.Writer
	messages i18n.Messages
	theme    Theme
	animator *StatusAnimator
	onActive func()
	active   bool
	stream   streamState
}

func NewEventReporter(out io.Writer, messages i18n.Messages, theme Theme) *EventReporter {
	return &EventReporter{
		out:      out,
		messages: messages,
		theme:    theme,
	}
}

func (r *EventReporter) SetAnimator(animator *StatusAnimator) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.animator = animator
}

type streamState struct {
	active             bool
	rendered           bool
	endedWithLineBreak bool
}

func (r *EventReporter) BeginTurn(onActive func()) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onActive = onActive
	r.active = false
	r.stream = streamState{}
	if r.animator != nil {
		r.animator.StartDelayed(r.messages.WaitingForResponse(), waitingAnimationDelay)
	}
}

func (r *EventReporter) EndTurn() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.animator != nil {
		r.animator.Stop()
	}
	r.closeStreamLocked()
	r.onActive = nil
}

func (r *EventReporter) StreamedAssistant() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stream.rendered
}

func (r *EventReporter) WriteEvent(event agent.Event) error {
	if r == nil || r.out == nil {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.markActiveLocked(event)
	return r.renderLocked(event)
}

func (r *EventReporter) renderLocked(event agent.Event) error {
	switch event.Type {
	case "plan_created":
		if r.animator != nil {
			r.animator.Stop()
		}
		r.closeStreamLocked()
		if _, err := fmt.Fprintln(r.out, r.theme.Info(r.messages.PlanHeader())); err != nil {
			return err
		}
		if strings.TrimSpace(event.Content) != "" {
			if _, err := fmt.Fprintln(r.out, r.theme.Muted(event.Content)); err != nil {
				return err
			}
		}
		return nil
	case "plan_step_started":
		if r.animator != nil {
			r.animator.Stop()
		}
		r.closeStreamLocked()
		if _, err := fmt.Fprintln(r.out, r.theme.Info(r.messages.PlanStepRunning(event.PlanIndex, event.PlanTotal, event.Content))); err != nil {
			return err
		}
		if r.animator != nil {
			r.animator.StartDelayed(r.messages.WaitingForResponse(), resumeAnimationDelay)
		}
		return nil
	case "plan_step_completed":
		if r.animator != nil {
			r.animator.Stop()
		}
		r.closeStreamLocked()
		_, err := fmt.Fprintln(r.out, r.theme.Success(r.messages.PlanStepCompleted(event.PlanIndex, event.PlanTotal, event.Content)))
		return err
	case "assistant_stream_start":
		if r.animator != nil {
			r.animator.Stop()
		}
		if r.stream.active {
			return nil
		}
		_, err := fmt.Fprintln(r.out, r.theme.Assistant(r.messages.AssistantLabel()))
		if err != nil {
			return err
		}
		r.stream.active = true
		r.stream.endedWithLineBreak = true
		return nil
	case "assistant_stream_delta":
		if !r.stream.active {
			if err := r.renderLocked(agent.Event{Type: "assistant_stream_start"}); err != nil {
				return err
			}
		}
		r.stream.rendered = true
		r.stream.endedWithLineBreak = strings.HasSuffix(event.Content, "\n")
		_, err := io.WriteString(r.out, event.Content)
		return err
	case "assistant_stream_end":
		r.closeStreamLocked()
		return nil
	case "tool_call":
		r.closeStreamLocked()
		if r.animator != nil {
			r.animator.StartNow(r.messages.RunningTool(event.ToolName))
			return nil
		}
		_, err := fmt.Fprintln(r.out, r.theme.Tool(r.messages.RunningTool(event.ToolName)))
		return err
	case "tool_result":
		r.closeStreamLocked()
		if event.Error != "" {
			if r.animator != nil {
				r.animator.Stop()
			}
			if err := r.writeFailureLocked(SummarizeFailure(r.messages, event.ToolName, event.Error, event.Content)); err != nil {
				return err
			}
			if r.animator != nil {
				r.animator.StartDelayed(r.messages.WaitingForResponse(), resumeAnimationDelay)
			}
			return nil
		}
		if r.animator != nil {
			r.animator.StartDelayed(r.messages.WaitingForResponse(), resumeAnimationDelay)
			return nil
		}
		return nil
	case "turn_error":
		if r.animator != nil {
			r.animator.Stop()
		}
		r.closeStreamLocked()
		if strings.EqualFold(strings.TrimSpace(event.Error), context.Canceled.Error()) {
			return nil
		}
		return r.writeFailureLocked(SummarizeFailure(r.messages, "", event.Error, event.Content))
	case "assistant_response":
		if r.animator != nil {
			r.animator.Stop()
		}
		return nil
	default:
		return nil
	}
}

func (r *EventReporter) markActiveLocked(event agent.Event) {
	if r.active || r.onActive == nil {
		return
	}
	switch event.Type {
	case "plan_created", "plan_step_started", "plan_step_completed", "assistant_stream_start", "assistant_stream_delta", "tool_call", "tool_result", "assistant_response", "model_response", "turn_error":
		r.active = true
		r.onActive()
	}
}

func (r *EventReporter) closeStreamLocked() {
	if !r.stream.active {
		return
	}
	if r.stream.rendered && !r.stream.endedWithLineBreak {
		fmt.Fprintln(r.out)
	}
	r.stream.active = false
	r.stream.endedWithLineBreak = true
}

func (r *EventReporter) writeFailureLocked(summary FailureSummary) error {
	if _, err := fmt.Fprintln(r.out, r.theme.Error(summary.Title)); err != nil {
		return err
	}
	if summary.Reason != "" {
		if _, err := fmt.Fprintln(r.out, r.theme.Warning(summary.Reason)); err != nil {
			return err
		}
	}
	if summary.Progress != "" {
		if _, err := fmt.Fprintln(r.out, r.theme.Muted(summary.Progress)); err != nil {
			return err
		}
	}
	if summary.Suggestion != "" {
		if _, err := fmt.Fprintln(r.out, r.theme.Info(summary.Suggestion)); err != nil {
			return err
		}
	}
	return nil
}
