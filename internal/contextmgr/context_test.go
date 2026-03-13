package contextmgr

import (
	"strings"
	"testing"

	"monet/internal/llm"
)

func TestCompactKeepsRecentMessagesAndBuildsSummary(t *testing.T) {
	manager := New(2)
	messages := []llm.Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "first answer"},
		{Role: "user", Content: "second question"},
		{Role: "assistant", Content: "second answer"},
	}

	summary, kept := manager.Compact("", messages)
	if !strings.Contains(summary, "user: first question") {
		t.Fatalf("missing first question summary: %s", summary)
	}
	if !strings.Contains(summary, "assistant: first answer") {
		t.Fatalf("missing first answer summary: %s", summary)
	}
	if len(kept) != 2 {
		t.Fatalf("unexpected kept count: %d", len(kept))
	}
	if kept[0].Content != "second question" || kept[1].Content != "second answer" {
		t.Fatalf("unexpected kept messages: %+v", kept)
	}
}

func TestCompactCarriesPreviousSummary(t *testing.T) {
	manager := New(1)
	summary, _ := manager.Compact("Earlier conversation summary:\n- user: old", []llm.Message{
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "reply"},
	})

	if !strings.Contains(summary, "user: old") {
		t.Fatalf("missing previous summary: %s", summary)
	}
	if !strings.Contains(summary, "user: next") {
		t.Fatalf("missing new summary: %s", summary)
	}
}
