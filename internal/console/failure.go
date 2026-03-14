package console

import (
	"strings"

	"monet/internal/i18n"
)

type FailureSummary struct {
	Title      string
	Reason     string
	Suggestion string
	Progress   string
}

func SummarizeFailure(messages i18n.Messages, toolName, reason, progress string) FailureSummary {
	reason = strings.TrimSpace(reason)
	progress = strings.TrimSpace(progress)

	title := messages.TaskFailed()
	if toolName != "" {
		title = messages.ToolFailed(toolName)
	}

	return FailureSummary{
		Title:      title,
		Reason:     messages.FailureReason(reason),
		Suggestion: messages.FailureSuggestion(suggestionFor(messages, toolName, reason)),
		Progress:   progressLine(messages, progress),
	}
}

func suggestionFor(messages i18n.Messages, toolName, reason string) string {
	lower := strings.ToLower(strings.TrimSpace(reason))

	switch {
	case strings.Contains(lower, "decode args"):
		return messages.SuggestionMalformedToolArguments()
	case toolName == "apply_patch" && (strings.Contains(lower, "patch") || strings.Contains(lower, "hunk") || strings.Contains(lower, "add file") || strings.Contains(lower, "update file")):
		return messages.SuggestionRegeneratePatch()
	case strings.Contains(lower, "maximum step count exceeded"):
		return messages.SuggestionNarrowTaskOrContinue()
	case strings.Contains(lower, "provider error"), strings.Contains(lower, "send request"), strings.Contains(lower, "read stream"), strings.Contains(lower, "decode response"):
		return messages.SuggestionRetryProvider()
	case toolName != "":
		return messages.SuggestionInspectAndRetry(toolName)
	default:
		return messages.SuggestionRetryOrRefine()
	}
}

func progressLine(messages i18n.Messages, progress string) string {
	if progress == "" {
		return ""
	}
	return messages.FailureProgress(progress)
}
