package console

import (
	"strings"
	"testing"

	"monet/internal/i18n"
)

func TestSummarizeFailureMarksMalformedApplyPatchAsNoChanges(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	summary := SummarizeFailure(messages, "apply_patch", "decode args: unexpected end of JSON input", "")
	if !strings.Contains(summary.Progress, messages.FailureNoWorkspaceChanges()) {
		t.Fatalf("expected no-change progress hint, got %q", summary.Progress)
	}
}

func TestSummarizeFailureLocalizesProviderStreamTimeout(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	summary := SummarizeFailure(messages, "", "model response timed out after 300s while reading the streaming output", "")
	if summary.Reason != messages.FailureReasonProviderStreamTimeout() {
		t.Fatalf("unexpected timeout reason: %q", summary.Reason)
	}
	if !strings.Contains(summary.Suggestion, messages.SuggestionRetryProvider()) {
		t.Fatalf("expected provider retry suggestion, got %q", summary.Suggestion)
	}
}

func TestSummarizeFailureMarksApplyPatchContextMissAsNoChanges(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	summary := SummarizeFailure(messages, "apply_patch", "tank_game.html: hunk context was not found", "")
	if !strings.Contains(summary.Progress, messages.FailureNoWorkspaceChanges()) {
		t.Fatalf("expected no-change progress hint, got %q", summary.Progress)
	}
	if !strings.Contains(summary.Suggestion, messages.SuggestionInspectAndRetry("apply_patch")) {
		t.Fatalf("expected inspect-and-retry suggestion, got %q", summary.Suggestion)
	}
}
