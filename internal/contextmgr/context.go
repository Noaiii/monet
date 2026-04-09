package contextmgr

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"monet/internal/llm"
)

const (
	defaultMaxMessages           = 12
	defaultMaxEntryChars         = 160
	defaultMaxLines              = 24
	defaultMaxToolOutputRunes    = 320
	defaultProtectedRecentWindow = 4
)

type Manager struct {
	MaxMessages        int
	MaxEntryChars      int
	MaxLines           int
	MaxToolOutputRunes int
}

func New(maxMessages int) *Manager {
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}
	return &Manager{
		MaxMessages:        maxMessages,
		MaxEntryChars:      defaultMaxEntryChars,
		MaxLines:           defaultMaxLines,
		MaxToolOutputRunes: defaultMaxToolOutputRunes,
	}
}

func (m *Manager) Compact(previousSummary string, messages []llm.Message) (string, []llm.Message) {
	summary, kept, _ := m.CompactWithReport(previousSummary, messages)
	return summary, kept
}

// CompactWithReport applies a light cleanup pass before the existing summary
// compaction. The cleanup keeps recent messages intact while trimming stale
// tool noise so long-running sessions stay more stable.
func (m *Manager) CompactWithReport(previousSummary string, messages []llm.Message) (string, []llm.Message, Report) {
	if m == nil {
		m = New(0)
	}

	report := Report{
		Stage:            m.waterlineStage(len(messages)),
		OriginalMessages: len(messages),
	}
	if len(messages) == 0 {
		return strings.TrimSpace(previousSummary), nil, report
	}

	cleaned, cleanedReport := m.lightCompact(messages)
	report.TrimmedToolOutputs = cleanedReport.TrimmedToolOutputs
	report.FoldedToolRounds = cleanedReport.FoldedToolRounds
	report.DeduplicatedFailures = cleanedReport.DeduplicatedFailures
	report.FinalMessages = len(cleaned)
	if len(cleaned) <= m.MaxMessages {
		return strings.TrimSpace(previousSummary), cleaned, report
	}

	if report.Stage != WaterlineSaturated {
		report.Stage = WaterlineCompacting
	}

	splitAt := len(cleaned) - m.MaxMessages
	older := cleaned[:splitAt]
	kept := cloneMessages(cleaned[splitAt:])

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
	report.FinalMessages = len(kept)
	report.SummaryLines = len(lines)

	if len(lines) == 0 {
		return "", kept, report
	}
	return "Earlier conversation summary:\n" + strings.Join(lines, "\n"), kept, report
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

func (m *Manager) lightCompact(messages []llm.Message) ([]llm.Message, Report) {
	if len(messages) == 0 {
		return nil, Report{}
	}

	protectedStart := len(messages) - defaultProtectedRecentWindow
	if protectedStart < 0 {
		protectedStart = 0
	}
	if protectedStart > len(messages)-m.MaxMessages && len(messages) > m.MaxMessages {
		protectedStart = len(messages) - m.MaxMessages
	}
	if protectedStart < 0 {
		protectedStart = 0
	}

	var (
		report      Report
		out         []llm.Message
		seenFailure = map[string]struct{}{}
	)

	for index := 0; index < len(messages); {
		msg := messages[index]
		if index < protectedStart && msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			if collapsed, next, ok := m.foldToolRound(messages, index, protectedStart); ok {
				out = append(out, collapsed)
				report.FoldedToolRounds++
				index = next
				continue
			}
		}

		msg = cloneMessage(msg)
		if index < protectedStart && msg.Role == "tool" {
			normalizedFailure := normalizeFailureMessage(msg.Content)
			if normalizedFailure != "" {
				if _, ok := seenFailure[normalizedFailure]; ok {
					report.DeduplicatedFailures++
					index++
					continue
				}
				seenFailure[normalizedFailure] = struct{}{}
			}

			if clipped := clipRunes(normalizeToolOutput(msg.Content), m.MaxToolOutputRunes); clipped != msg.Content {
				msg.Content = clipped
				report.TrimmedToolOutputs++
			}
		}

		out = append(out, msg)
		index++
	}
	return out, report
}

func (m *Manager) foldToolRound(messages []llm.Message, start, protectedStart int) (llm.Message, int, bool) {
	msg := messages[start]
	end := start + 1
	for end < len(messages) && messages[end].Role == "tool" {
		end++
	}
	if end == start+1 || end > protectedStart {
		return llm.Message{}, start, false
	}

	summary := m.summarizeToolRound(msg, messages[start+1:end])
	if summary == "" {
		return llm.Message{}, start, false
	}
	return llm.Message{
		Role:    "assistant",
		Content: summary,
	}, end, true
}

func (m *Manager) summarizeToolRound(msg llm.Message, toolResults []llm.Message) string {
	if len(toolResults) == 0 {
		return ""
	}

	var names []string
	for _, call := range msg.ToolCalls {
		if name := strings.TrimSpace(call.Name); name != "" {
			names = append(names, name)
		}
	}

	parts := make([]string, 0, len(toolResults)+1)
	if content := normalize(msg.Content); content != "" {
		parts = append(parts, clipRunes(content, m.MaxEntryChars))
	}
	if len(names) > 0 {
		parts = append(parts, "Requested tools: "+strings.Join(names, ", "))
	}
	for _, result := range toolResults {
		if line := summarizeToolResult(result.Content, m.MaxEntryChars); line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, " | ")
}

func summarizeToolResult(content string, limit int) string {
	content = normalizeToolOutput(content)
	if content == "" {
		return ""
	}
	if strings.HasPrefix(content, "ERROR:") {
		content = "Tool error: " + strings.TrimSpace(strings.TrimPrefix(content, "ERROR:"))
	} else {
		content = "Tool result: " + content
	}
	return clipRunes(content, limit)
}

func normalizeToolOutput(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) > 8 {
		lines = lines[:8]
	}
	return normalize(strings.Join(lines, "\n"))
}

func normalizeFailureMessage(content string) string {
	content = normalizeToolOutput(content)
	if !strings.HasPrefix(content, "ERROR:") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(content, "ERROR:"))
}

func clipRunes(text string, limit int) string {
	if limit <= 0 || text == "" {
		return text
	}
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	runes := []rune(text)
	return string(runes[:limit]) + "..."
}

func (m *Manager) waterlineStage(count int) WaterlineStage {
	switch {
	case count > m.MaxMessages*2:
		return WaterlineSaturated
	case count > m.MaxMessages:
		return WaterlineCompacting
	case count >= warningThreshold(m.MaxMessages):
		return WaterlineWarning
	default:
		return WaterlineNormal
	}
}

func warningThreshold(maxMessages int) int {
	if maxMessages <= 1 {
		return maxMessages
	}
	threshold := (maxMessages * 4) / 5
	if threshold < 1 {
		return 1
	}
	return threshold
}

func cloneMessage(message llm.Message) llm.Message {
	cloned := message
	if len(message.ToolCalls) > 0 {
		cloned.ToolCalls = append([]llm.ToolCall(nil), message.ToolCalls...)
	}
	return cloned
}

func cloneMessages(messages []llm.Message) []llm.Message {
	out := make([]llm.Message, len(messages))
	for index, message := range messages {
		out[index] = cloneMessage(message)
	}
	return out
}
