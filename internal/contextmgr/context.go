package contextmgr

import (
	"fmt"
	"strings"

	"monet/internal/llm"
)

const (
	defaultMaxMessages   = 12
	defaultMaxEntryChars = 160
	defaultMaxLines      = 24
)

type Manager struct {
	MaxMessages   int
	MaxEntryChars int
	MaxLines      int
}

func New(maxMessages int) *Manager {
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}
	return &Manager{
		MaxMessages:   maxMessages,
		MaxEntryChars: defaultMaxEntryChars,
		MaxLines:      defaultMaxLines,
	}
}

func (m *Manager) Compact(previousSummary string, messages []llm.Message) (string, []llm.Message) {
	if m == nil {
		m = New(0)
	}
	if len(messages) <= m.MaxMessages {
		return strings.TrimSpace(previousSummary), cloneMessages(messages)
	}

	splitAt := len(messages) - m.MaxMessages
	older := messages[:splitAt]
	kept := cloneMessages(messages[splitAt:])

	var lines []string
	if summary := strings.TrimSpace(stripSummaryPrefix(previousSummary)); summary != "" {
		lines = append(lines, strings.Split(summary, "\n")...)
	}
	for _, msg := range older {
		if line := m.summarizeMessage(msg); line != "" {
			lines = append(lines, line)
		}
	}

	if len(lines) > m.MaxLines {
		lines = lines[len(lines)-m.MaxLines:]
	}

	if len(lines) == 0 {
		return "", kept
	}
	return "Earlier conversation summary:\n" + strings.Join(lines, "\n"), kept
}

func (m *Manager) summarizeMessage(msg llm.Message) string {
	var content string

	switch msg.Role {
	case "assistant":
		if strings.TrimSpace(msg.Content) != "" {
			content = msg.Content
		} else if len(msg.ToolCalls) > 0 {
			var names []string
			for _, call := range msg.ToolCalls {
				names = append(names, call.Name)
			}
			content = "requested tools: " + strings.Join(names, ", ")
		}
	default:
		content = msg.Content
	}

	content = normalize(content)
	if content == "" {
		return ""
	}
	if len(content) > m.MaxEntryChars {
		content = content[:m.MaxEntryChars] + "..."
	}
	return fmt.Sprintf("- %s: %s", msg.Role, content)
}

func stripSummaryPrefix(summary string) string {
	summary = strings.TrimSpace(summary)
	return strings.TrimPrefix(summary, "Earlier conversation summary:\n")
}

func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\r\n", "\n")), " ")
}

func cloneMessages(messages []llm.Message) []llm.Message {
	out := make([]llm.Message, len(messages))
	copy(out, messages)
	return out
}
