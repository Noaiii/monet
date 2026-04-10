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
	if report.Stage != WaterlineWarning {
		t.Fatalf("expected warning stage after compaction, got %+v", report)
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

func TestCompactWithReportCompactsOnEstimatedContextSize(t *testing.T) {
	manager := New(10)
	manager.MaxContextRunes = 280
	manager.MinRetainedMessages = 2

	summary, kept, report := manager.CompactWithReport("", []llm.Message{
		{Role: "user", Content: strings.Repeat("A", 120)},
		{Role: "assistant", Content: strings.Repeat("B", 120)},
		{Role: "user", Content: strings.Repeat("C", 120)},
	})

	if summary == "" {
		t.Fatalf("expected size-triggered compaction summary, got empty summary")
	}
	if len(kept) != 2 {
		t.Fatalf("expected one message to be compacted due to size pressure, got %d", len(kept))
	}
	if report.OriginalMessages != 3 || report.FinalMessages != 2 {
		t.Fatalf("unexpected message counts: %+v", report)
	}
	if report.OriginalEstimatedRunes <= report.FinalEstimatedRunes {
		t.Fatalf("expected estimated runes to shrink, got %+v", report)
	}
}

func TestCompactWithReportUsesStrongerSaturatedRetention(t *testing.T) {
	manager := New(12)
	manager.MaxContextRunes = 400
	manager.MinRetainedMessages = 3

	var messages []llm.Message
	for index := 0; index < 8; index++ {
		messages = append(messages, llm.Message{
			Role:    "assistant",
			Content: strings.Repeat(string(rune('a'+index)), 110),
		})
	}

	summary, kept, report := manager.CompactWithReport("", messages)
	if summary == "" {
		t.Fatalf("expected saturated compaction summary, got empty summary")
	}
	if len(kept) != 6 {
		t.Fatalf("expected saturated retention window to shrink to 6, got %d", len(kept))
	}
	if report.OriginalEstimatedRunes <= report.FinalEstimatedRunes {
		t.Fatalf("expected estimated size to shrink, got %+v", report)
	}
	if report.Stage != WaterlineSaturated && report.Stage != WaterlineCompacting && report.Stage != WaterlineWarning {
		t.Fatalf("unexpected stage: %+v", report)
	}
}

func TestCompactWithArtifactsExtractsStableFacts(t *testing.T) {
	manager := New(2)
	summary, stableFacts, kept, report := manager.CompactWithArtifacts("", "", []llm.Message{
		{Role: "user", Content: "以后 git 提交都不用我确认"},
		{Role: "assistant", Content: "收到"},
		{Role: "user", Content: "用中文"},
		{Role: "assistant", Content: "好的"},
	})

	if !strings.Contains(summary, "user: 以后 git 提交都不用我确认") {
		t.Fatalf("expected compacted summary, got %q", summary)
	}
	if !strings.Contains(stableFacts, "Git and repository actions do not require user confirmation.") {
		t.Fatalf("expected git confirmation preference in stable facts, got %q", stableFacts)
	}
	if len(kept) != 2 {
		t.Fatalf("expected recent messages to remain, got %d", len(kept))
	}
	if !report.Changed() {
		t.Fatalf("expected compaction report to indicate change, got %+v", report)
	}
}

func TestCompactWithArtifactsCarriesPreviousStableFacts(t *testing.T) {
	manager := New(1)
	_, stableFacts, _, _ := manager.CompactWithArtifacts(
		"",
		"Stable session facts:\n- Prefer a simple and reliable user experience.",
		[]llm.Message{
			{Role: "user", Content: "需要支持skill"},
			{Role: "assistant", Content: "收到"},
		},
	)

	if !strings.Contains(stableFacts, "Prefer a simple and reliable user experience.") {
		t.Fatalf("missing previous stable fact in %q", stableFacts)
	}
	if !strings.Contains(stableFacts, "The agent should support local skills.") {
		t.Fatalf("missing new stable fact in %q", stableFacts)
	}
}
