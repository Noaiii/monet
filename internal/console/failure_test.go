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
