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

func TestCompactWithReportLightlyCleansStaleToolNoise(t *testing.T) {
	manager := New(12)
	manager.MaxToolOutputRunes = 40

	messages := []llm.Message{
		{
			Role:    "assistant",
			Content: "先检查目录，再决定如何生成文件",
			ToolCalls: []llm.ToolCall{
				{ID: "tool-1", Name: "list_files"},
			},
		},
		{Role: "tool", ToolCallID: "tool-1", Content: strings.Repeat("A", 200)},
		{Role: "tool", ToolCallID: "tool-1", Content: "ERROR: provider timeout"},
		{Role: "tool", ToolCallID: "tool-1", Content: "ERROR: provider timeout"},
		{Role: "assistant", Content: "中间结果 1"},
		{Role: "assistant", Content: "中间结果 2"},
		{Role: "assistant", Content: "中间结果 3"},
		{Role: "assistant", Content: "中间结果 4"},
		{Role: "user", Content: "继续"},
	}

	summary, kept, report := manager.CompactWithReport("", messages)
	if summary != "" {
		t.Fatalf("did not expect full summary compaction, got %q", summary)
	}
	if len(kept) != 6 {
		t.Fatalf("expected folded tool round to reduce message count, got %d", len(kept))
	}
	if kept[0].Role != "assistant" || !strings.Contains(kept[0].Content, "Requested tools: list_files") {
		t.Fatalf("expected assistant tool round summary, got %+v", kept[0])
	}
	if report.FoldedToolRounds != 1 {
		t.Fatalf("expected folded tool rounds, got %+v", report)
	}
}

func TestCompactWithReportProducesSummaryAndStats(t *testing.T) {
	manager := New(2)
	summary, kept, report := manager.CompactWithReport("", []llm.Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "first answer"},
		{Role: "user", Content: "second question"},
		{Role: "assistant", Content: "second answer"},
	})

	if !strings.Contains(summary, "user: first question") {
		t.Fatalf("missing first question summary: %s", summary)
	}
	if len(kept) != 2 {
		t.Fatalf("unexpected kept count: %d", len(kept))
	}
	if report.Stage != WaterlineCompacting {
		t.Fatalf("expected compacting stage, got %+v", report)
	}
	if report.OriginalMessages != 4 || report.FinalMessages != 2 {
		t.Fatalf("unexpected compaction counts: %+v", report)
	}
	if report.SummaryLines == 0 {
		t.Fatalf("expected summary lines, got %+v", report)
	}
}

func TestCompactWithReportTrimsAndDeduplicatesStaleToolResults(t *testing.T) {
	manager := New(12)
	manager.MaxToolOutputRunes = 30

	_, kept, report := manager.CompactWithReport("", []llm.Message{
		{Role: "tool", Content: strings.Repeat("B", 120)},
		{Role: "tool", Content: "ERROR: malformed patch"},
		{Role: "tool", Content: "ERROR: malformed patch"},
		{Role: "assistant", Content: "中间结果 1"},
		{Role: "assistant", Content: "中间结果 2"},
		{Role: "assistant", Content: "中间结果 3"},
		{Role: "assistant", Content: "中间结果 4"},
		{Role: "assistant", Content: "中间结果 5"},
	})

	if report.TrimmedToolOutputs != 1 {
		t.Fatalf("expected one trimmed tool output, got %+v", report)
	}
	if report.DeduplicatedFailures != 1 {
		t.Fatalf("expected one deduplicated failure, got %+v", report)
	}
	if len(kept) != 7 {
		t.Fatalf("expected one duplicate failure to be removed, got %d messages", len(kept))
	}
	if !strings.HasSuffix(kept[0].Content, "...") {
		t.Fatalf("expected clipped tool output, got %+v", kept[0])
	}
}
