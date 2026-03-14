package console

import (
	"bytes"
	"testing"

	"monet/internal/agent"
	"monet/internal/i18n"
)

func TestEventReporterPrintsToolCalls(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:     "tool_call",
		ToolName: "read_file",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if got := out.String(); got == "" || !bytes.Contains([]byte(got), []byte("read_file")) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func TestEventReporterPrintsToolFailures(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	if err := reporter.WriteEvent(agent.Event{
		Type:     "tool_result",
		ToolName: "run_command",
		Error:    "boom",
	}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	if got := out.String(); got == "" || !bytes.Contains([]byte(got), []byte("run_command")) {
		t.Fatalf("unexpected output: %q", got)
	}
}

func TestEventReporterStreamsAssistantResponse(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	reporter := NewEventReporter(&out, messages, Theme{})
	reporter.BeginTurn(nil)

	events := []agent.Event{
		{Type: "assistant_stream_start"},
		{Type: "assistant_stream_delta", Content: "你好"},
		{Type: "assistant_stream_delta", Content: "，世界"},
		{Type: "assistant_stream_end"},
	}
	for _, event := range events {
		if err := reporter.WriteEvent(event); err != nil {
			t.Fatalf("write event: %v", err)
		}
	}
	reporter.EndTurn()

	got := out.String()
	if !bytes.Contains([]byte(got), []byte("Monet")) || !bytes.Contains([]byte(got), []byte("你好，世界")) {
		t.Fatalf("unexpected streamed output: %q", got)
	}
	if !reporter.StreamedAssistant() {
		t.Fatal("expected streamed assistant state")
	}
}
