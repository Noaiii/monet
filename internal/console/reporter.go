package console

import (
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
}

func (r *EventReporter) EndTurn() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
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
	case "assistant_stream_start":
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
		_, err := fmt.Fprintln(r.out, r.theme.Tool(r.messages.RunningTool(event.ToolName)))
		return err
	case "tool_result":
		r.closeStreamLocked()
		if event.Error != "" {
			_, err := fmt.Fprintln(r.out, r.theme.Error(r.messages.ToolFailed(event.ToolName)))
			return err
		}
		return nil
	case "turn_error":
		r.closeStreamLocked()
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
	case "assistant_stream_start", "assistant_stream_delta", "tool_call", "tool_result", "assistant_response", "model_response", "turn_error":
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
