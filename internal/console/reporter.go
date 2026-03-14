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
}

func NewEventReporter(out io.Writer, messages i18n.Messages) *EventReporter {
	return &EventReporter{
		out:      out,
		messages: messages,
	}
}

func (r *EventReporter) WriteEvent(event agent.Event) error {
	if r == nil || r.out == nil {
		return nil
	}
	if event.Type != "tool_call" {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	_, err := fmt.Fprintln(r.out, r.messages.RunningTool(event.ToolName))
	return err
}
