package console

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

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
	status   statusLineState
	stream   streamState
}

const delegateToolName = "delegate_read_only"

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

type statusLineState struct {
	message string
	delay   time.Duration
}

func (r *EventReporter) BeginTurn(onActive func()) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onActive = onActive
	r.active = false
	r.status = statusLineState{}
	r.stream = streamState{}
	r.startStatusLocked(r.messages.WaitingForResponse(), waitingAnimationDelay)
}

func (r *EventReporter) EndTurn() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopStatusLocked()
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

// SuspendStatusLine stops the transient status rendering before the interactive
// loop prints foreground input or control output onto the terminal.
func (r *EventReporter) SuspendStatusLine() {
	if r == nil {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.animator != nil {
		r.animator.Stop()
	}
	r.closeStreamLocked()
}

// ResumeStatusLine restores the last transient status line after foreground
// interactive output has been rendered and the task is still active.
func (r *EventReporter) ResumeStatusLine() {
	if r == nil {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.resumeStatusLocked()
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
		r.stopStatusLocked()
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
		r.stopStatusLocked()
		r.closeStreamLocked()
		if _, err := fmt.Fprintln(r.out, r.theme.Info(r.messages.PlanStepRunning(event.PlanIndex, event.PlanTotal, event.Content))); err != nil {
			return err
		}
		r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
		return nil
	case "plan_step_completed":
		r.stopStatusLocked()
		r.closeStreamLocked()
		_, err := fmt.Fprintln(r.out, r.theme.Success(r.messages.PlanStepCompleted(event.PlanIndex, event.PlanTotal, event.Content)))
		return err
	case "delegate_started":
		r.closeStreamLocked()
		r.startStatusLocked(r.messages.RunningDelegate(compactReporterPreview(event.Content, 64)), 0)
		if r.animator != nil {
			return nil
		}
		_, err := fmt.Fprintln(r.out, r.theme.Tool(r.messages.RunningDelegate(compactReporterPreview(event.Content, 64))))
		return err
	case "delegate_completed":
		r.stopStatusLocked()
		r.closeStreamLocked()
		if _, err := fmt.Fprintln(r.out, r.theme.Muted(r.messages.DelegateCompleted(compactReporterPreview(event.Content, 96)))); err != nil {
			return err
		}
		r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
		return nil
	case "delegate_failed":
		r.stopStatusLocked()
		r.closeStreamLocked()
		if _, err := fmt.Fprintln(r.out, r.theme.Warning(r.messages.DelegateFailed(compactReporterPreview(event.Content, 64)))); err != nil {
			return err
		}
		if strings.TrimSpace(event.Error) != "" {
			if _, err := fmt.Fprintln(r.out, r.theme.Warning(r.messages.StatusRuntimeError(event.Error))); err != nil {
				return err
			}
		}
		r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
		return nil
	case "delegate_cancelled":
		r.stopStatusLocked()
		r.closeStreamLocked()
		_, err := fmt.Fprintln(r.out, r.theme.Muted(r.messages.DelegateCancelled(compactReporterPreview(event.Content, 64))))
		return err
	case "assistant_stream_start":
		r.stopStatusLocked()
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
		r.startStatusLocked(r.messages.RunningTool(event.ToolName), 0)
		if r.animator != nil {
			return nil
		}
		_, err := fmt.Fprintln(r.out, r.theme.Tool(r.messages.RunningTool(event.ToolName)))
		return err
	case "tool_result":
		r.closeStreamLocked()
		if event.Error != "" {
			if suppress, keepWaiting := suppressDelegateToolFailure(event); suppress {
				r.stopStatusLocked()
				if keepWaiting {
					r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
				}
				return nil
			}
			r.stopStatusLocked()
			if err := r.writeFailureLocked(SummarizeFailure(r.messages, event.ToolName, event.Error, event.Content)); err != nil {
				return err
			}
			// Tool failures are usually intermediate in the LLM -> tool -> LLM loop.
			// Make that explicit before the spinner resumes so users know the task
			// did not silently stop.
			if _, err := fmt.Fprintln(r.out, r.theme.Muted(r.messages.TaskToolFailureContinuing())); err != nil {
				return err
			}
			r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
			return nil
		}
		r.startStatusLocked(r.messages.WaitingForResponse(), resumeAnimationDelay)
		if r.animator != nil {
			return nil
		}
		return nil
	case "turn_error":
		r.stopStatusLocked()
		r.closeStreamLocked()
		if strings.EqualFold(strings.TrimSpace(event.Error), context.Canceled.Error()) {
			return nil
		}
		return r.writeFailureLocked(SummarizeFailure(r.messages, "", event.Error, event.Content))
	case "assistant_response":
		r.stopStatusLocked()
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
	case "plan_created", "plan_step_started", "plan_step_completed", "delegate_started", "delegate_completed", "delegate_failed", "delegate_cancelled", "assistant_stream_start", "assistant_stream_delta", "tool_call", "tool_result", "assistant_response", "model_response", "turn_error":
		r.active = true
		r.onActive()
	}
}

func suppressDelegateToolFailure(event agent.Event) (suppress bool, keepWaiting bool) {
	if strings.TrimSpace(event.ToolName) != delegateToolName || strings.TrimSpace(event.Error) == "" {
		return false, false
	}
	lower := strings.ToLower(strings.TrimSpace(event.Error))
	switch {
	case lower == context.Canceled.Error():
		return true, false
	case strings.HasPrefix(lower, "read-only delegate failed:"):
		return true, true
	default:
		return false, false
	}
}

func compactReporterPreview(text string, limit int) string {
	text = strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if text == "" || limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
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

func (r *EventReporter) startStatusLocked(message string, delay time.Duration) {
	r.status = statusLineState{
		message: message,
		delay:   delay,
	}
	if r.animator == nil {
		return
	}
	if delay <= 0 {
		r.animator.StartNow(message)
		return
	}
	r.animator.StartDelayed(message, delay)
}

func (r *EventReporter) stopStatusLocked() {
	if r.animator != nil {
		r.animator.Stop()
	}
	r.status = statusLineState{}
}

func (r *EventReporter) resumeStatusLocked() {
	if r.animator == nil || strings.TrimSpace(r.status.message) == "" {
		return
	}
	if r.status.delay <= 0 {
		r.animator.StartNow(r.status.message)
		return
	}
	r.animator.StartDelayed(r.status.message, r.status.delay)
}
