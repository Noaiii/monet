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
		Progress:   progressLine(messages, toolName, reason, progress),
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

func progressLine(messages i18n.Messages, toolName, reason, progress string) string {
	if progress == "" {
		if toolName == "apply_patch" && patchFailureChangedNothing(reason) {
			return messages.FailureProgress(messages.FailureNoWorkspaceChanges())
		}
		return ""
	}
	return messages.FailureProgress(progress)
}

// patchFailureChangedNothing recognizes parse/format failures that happen before
// apply_patch starts touching workspace files, so the UI can state that no
// changes were applied.
func patchFailureChangedNothing(reason string) bool {
	lower := strings.ToLower(strings.TrimSpace(reason))
	return strings.Contains(lower, "decode args") ||
		strings.Contains(lower, "patch is required") ||
		strings.Contains(lower, "patch must start with") ||
		strings.Contains(lower, "patch is empty") ||
		strings.Contains(lower, "patch does not contain any actions") ||
		strings.Contains(lower, "missing *** end patch") ||
		strings.Contains(lower, "unexpected patch line") ||
		strings.Contains(lower, "invalid hunk line") ||
		strings.Contains(lower, "empty hunk")
}
