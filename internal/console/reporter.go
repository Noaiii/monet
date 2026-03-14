package console

import (
	"fmt"
	"io"
	"sync"

	"monet/internal/agent"
	"monet/internal/i18n"
)

type EventReporter struct {
	mu       sync.Mutex
	out      io.Writer
	messages i18n.Messages
	theme    Theme
}

func NewEventReporter(out io.Writer, messages i18n.Messages, theme Theme) *EventReporter {
	return &EventReporter{
		out:      out,
		messages: messages,
		theme:    theme,
	}
}

func (r *EventReporter) WriteEvent(event agent.Event) error {
	if r == nil || r.out == nil {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	line := r.render(event)
	if line == "" {
		return nil
	}

	_, err := fmt.Fprintln(r.out, line)
	return err
}

func (r *EventReporter) render(event agent.Event) string {
	switch event.Type {
	case "tool_call":
		return r.theme.Tool(r.messages.RunningTool(event.ToolName))
	case "tool_result":
		if event.Error != "" {
			return r.theme.Error(r.messages.ToolFailed(event.ToolName))
		}
		return ""
	default:
		return ""
	}
}
