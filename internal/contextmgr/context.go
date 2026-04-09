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
	defaultMaxContextRunesFactor = 480
	defaultProtectedRecentWindow = 4
	defaultMinRetainedMessages   = 4
)

type Manager struct {
	MaxMessages         int
	MaxEntryChars       int
	MaxLines            int
	MaxToolOutputRunes  int
	MaxContextRunes     int
	MinRetainedMessages int
}

func New(maxMessages int) *Manager {
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}
	return &Manager{
		MaxMessages:         maxMessages,
		MaxEntryChars:       defaultMaxEntryChars,
		MaxLines:            defaultMaxLines,
		MaxToolOutputRunes:  defaultMaxToolOutputRunes,
		MaxContextRunes:     maxMessages*defaultMaxContextRunesFactor + defaultMaxLines*defaultMaxEntryChars,
		MinRetainedMessages: defaultMinRetainedMessages,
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
		OriginalMessages:       len(messages),
		OriginalEstimatedRunes: m.estimateContextRunes(previousSummary, messages),
	}
	report.Stage = m.waterlineStage(report.OriginalMessages, report.OriginalEstimatedRunes)
	if len(messages) == 0 {
		report.FinalEstimatedRunes = report.OriginalEstimatedRunes
		return strings.TrimSpace(previousSummary), nil, report
	}

	cleaned, cleanedReport := m.lightCompact(messages)
	report.TrimmedToolOutputs = cleanedReport.TrimmedToolOutputs
	report.FoldedToolRounds = cleanedReport.FoldedToolRounds
	report.DeduplicatedFailures = cleanedReport.DeduplicatedFailures
	report.FinalMessages = len(cleaned)
	report.FinalEstimatedRunes = m.estimateContextRunes(previousSummary, cleaned)
	triggerStage := m.waterlineStage(report.FinalMessages, report.FinalEstimatedRunes)
	if !m.shouldCompact(triggerStage) {
		report.Stage = triggerStage
		return strings.TrimSpace(previousSummary), cleaned, report
	}

	splitAt, kept := m.compactionBoundary(cleaned, triggerStage)
	older := cleaned[:splitAt]

	var lines []string
	if summary := strings.TrimSpace(stripSummaryPrefix(previousSummary)); summary != "" {
		lines = append(lines, strings.Split(summary, "\n")...)
	}
	for _, msg := range older {
		if line := m.summarizeMessage(msg, m.summaryEntryLimit(triggerStage)); line != "" {
			lines = append(lines, line)
		}
	}

	if len(lines) > m.summaryLineLimit(triggerStage) {
		lines = lines[len(lines)-m.summaryLineLimit(triggerStage):]
	}
	nextSummary := ""
	if len(lines) > 0 {
		nextSummary = "Earlier conversation summary:\n" + strings.Join(lines, "\n")
	}

	report.FinalMessages = len(kept)
	report.FinalEstimatedRunes = m.estimateContextRunes(nextSummary, kept)
	report.Stage = m.waterlineStage(report.FinalMessages, report.FinalEstimatedRunes)
	if strings.TrimSpace(nextSummary) != strings.TrimSpace(previousSummary) {
		report.SummaryLines = len(lines)
	}
	return nextSummary, kept, report
}

func (m *Manager) summarizeMessage(msg llm.Message, limit int) string {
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
	content = clipRunes(content, limit)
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

func (m *Manager) waterlineStage(count int, estimatedRunes int) WaterlineStage {
	messageStage := messageWaterlineStage(count, m.MaxMessages)
	sizeStage := sizeWaterlineStage(estimatedRunes, m.maxContextRunes())
	if waterlineRank(sizeStage) > waterlineRank(messageStage) {
		return sizeStage
	}
	return messageStage
}

func (m *Manager) shouldCompact(stage WaterlineStage) bool {
	return waterlineRank(stage) >= waterlineRank(WaterlineCompacting)
}

func (m *Manager) estimateContextRunes(summary string, messages []llm.Message) int {
	total := utf8.RuneCountInString(strings.TrimSpace(summary))
	for _, message := range messages {
		total += estimateMessageRunes(message)
	}
	return total
}

func (m *Manager) compactionBoundary(messages []llm.Message, stage WaterlineStage) (int, []llm.Message) {
	if len(messages) == 0 {
		return 0, nil
	}

	keepCount := m.targetRetainedMessages(stage, len(messages))
	splitAt := len(messages) - keepCount
	if splitAt < 0 {
		splitAt = 0
	}
	return splitAt, cloneMessages(messages[splitAt:])
}

func (m *Manager) targetRetainedMessages(stage WaterlineStage, total int) int {
	if total <= 0 {
		return 0
	}

	minKeep := m.minRetainedMessages(total)
	maxKeep := minInt(total, m.MaxMessages)
	if maxKeep <= 0 {
		maxKeep = total
	}

	switch stage {
	case WaterlineSaturated:
		keep := maxInt(m.MaxMessages/2, minKeep)
		if total > minKeep {
			keep = minInt(keep, total-1)
		}
		return clampInt(keep, minKeep, total)
	case WaterlineCompacting:
		if total > maxKeep {
			return clampInt(maxKeep, minKeep, total)
		}
		if total > minKeep {
			return total - 1
		}
	}
	if total < minKeep {
		return total
	}
	return clampInt(maxKeep, minKeep, total)
}

func (m *Manager) summaryLineLimit(stage WaterlineStage) int {
	switch stage {
	case WaterlineSaturated:
		return minInt(m.MaxLines, maxInt(8, m.MaxLines/2))
	default:
		return m.MaxLines
	}
}

func (m *Manager) summaryEntryLimit(stage WaterlineStage) int {
	switch stage {
	case WaterlineSaturated:
		return minInt(m.MaxEntryChars, 80)
	case WaterlineCompacting:
		return minInt(m.MaxEntryChars, maxInt(96, (m.MaxEntryChars*3)/4))
	default:
		return m.MaxEntryChars
	}
}

func (m *Manager) maxContextRunes() int {
	if m.MaxContextRunes > 0 {
		return m.MaxContextRunes
	}
	return maxInt(
		m.MaxMessages*defaultMaxContextRunesFactor+defaultMaxLines*defaultMaxEntryChars,
		defaultMaxContextRunesFactor,
	)
}

func (m *Manager) minRetainedMessages(total int) int {
	if total <= 0 {
		return 0
	}
	minKeep := m.MinRetainedMessages
	if minKeep <= 0 {
		minKeep = defaultMinRetainedMessages
	}
	if m.MaxMessages > 0 && minKeep > m.MaxMessages {
		minKeep = m.MaxMessages
	}
	if minKeep > total {
		return total
	}
	return minKeep
}

func messageWaterlineStage(count int, limit int) WaterlineStage {
	if limit <= 0 {
		return WaterlineNormal
	}
	switch {
	case count > limit*2:
		return WaterlineSaturated
	case count > limit:
		return WaterlineCompacting
	case count >= warningThreshold(limit):
		return WaterlineWarning
	default:
		return WaterlineNormal
	}
}

func sizeWaterlineStage(estimatedRunes int, limit int) WaterlineStage {
	if limit <= 0 {
		return WaterlineNormal
	}
	switch {
	case estimatedRunes > (limit*5)/4:
		return WaterlineSaturated
	case estimatedRunes > limit:
		return WaterlineCompacting
	case estimatedRunes >= warningThreshold(limit):
		return WaterlineWarning
	default:
		return WaterlineNormal
	}
}

func warningThreshold(limit int) int {
	if limit <= 1 {
		return limit
	}
	threshold := (limit * 4) / 5
	if threshold < 1 {
		return 1
	}
	return threshold
}

func estimateMessageRunes(message llm.Message) int {
	total := utf8.RuneCountInString(message.Role) + utf8.RuneCountInString(message.Content) + 12
	for _, call := range message.ToolCalls {
		total += utf8.RuneCountInString(call.Name) + utf8.RuneCountInString(string(call.Arguments)) + 16
	}
	return total
}

func waterlineRank(stage WaterlineStage) int {
	switch stage {
	case WaterlineSaturated:
		return 4
	case WaterlineCompacting:
		return 3
	case WaterlineWarning:
		return 2
	default:
		return 1
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(value, lower, upper int) int {
	if value < lower {
		return lower
	}
	if value > upper {
		return upper
	}
	return value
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
