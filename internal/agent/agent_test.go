package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"monet/internal/contextmgr"
	"monet/internal/llm"
	"monet/internal/policy"
	"monet/internal/tools"
)

func TestSessionKeepsHistoryAcrossTurns(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "first answer"},
			{Content: "second answer"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()

	if _, err := session.RunTurn(context.Background(), "first question"); err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "second question"); err != nil {
		t.Fatalf("second turn: %v", err)
	}

	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	second := client.requests[1]
	if len(second.Messages) != 3 {
		t.Fatalf("unexpected second turn message count: %d", len(second.Messages))
	}
	if second.Messages[0].Role != "user" || second.Messages[0].Content != "first question" {
		t.Fatalf("missing first user message: %+v", second.Messages[0])
	}
	if second.Messages[1].Role != "assistant" || second.Messages[1].Content != "first answer" {
		t.Fatalf("missing first assistant message: %+v", second.Messages[1])
	}
	if second.Messages[2].Role != "user" || second.Messages[2].Content != "second question" {
		t.Fatalf("missing second user message: %+v", second.Messages[2])
	}
}

func TestSessionSystemAdditionIsIncluded(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "ok"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	session.SetSystemAddition("skills", "## Skill: backend-review\nUse it when relevant.")

	if _, err := session.RunTurn(context.Background(), "review this change"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	if len(client.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	if got := client.requests[0].SystemPrompt; got == "" || got == runner.systemPrompt() {
		t.Fatalf("expected enriched system prompt, got: %q", got)
	}
}

func TestSessionSystemPromptSeparatesMemoizedAndVolatileSections(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "ok"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	session.SetSystemAddition("skills", "## Skill: backend-review\nUse it when relevant.")
	session.SetSystemAddition("conversation_summary", "Earlier conversation summary:\n- inspected repo")
	session.SetSystemAddition("turn:workspace_status", "Workspace note: branch main with dirty files.")
	session.PrimeTaskBrief("修复输入协调问题")

	if _, err := session.RunTurn(context.Background(), "修复输入协调问题"); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	got := client.requests[0].SystemPrompt
	for _, want := range []string{
		"## Stable operating instructions",
		"## Session memory and reusable context",
		"## Current task and volatile runtime context",
		"## Skill: backend-review",
		"Earlier conversation summary:",
		"Active task brief:",
		"Workspace note: branch main with dirty files.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in system prompt: %s", want, got)
		}
	}

	memoizedIndex := strings.Index(got, "## Session memory and reusable context")
	volatileIndex := strings.Index(got, "## Current task and volatile runtime context")
	if memoizedIndex < 0 || volatileIndex < 0 || memoizedIndex >= volatileIndex {
		t.Fatalf("expected memoized section before volatile section, got: %s", got)
	}
	if strings.Index(got, "Active task brief:") < volatileIndex {
		t.Fatalf("expected task brief in volatile section, got: %s", got)
	}
}

func TestSessionApprovalDenialPreventsToolExecution(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:        "call-1",
						Name:      "apply_patch",
						Arguments: json.RawMessage(`{"patch":"*** Begin Patch\n*** Add File: hello.txt\n+hi\n*** End Patch"}`),
					},
				},
			},
			{Content: "done"},
		},
	}
	tool := &fakeTool{name: "apply_patch"}
	approver := &fakeApprover{err: fmt.Errorf("approval denied for apply_patch")}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
		Tools:    []tools.Tool{tool},
		ApproverFactory: func() policy.Approver {
			return approver
		},
	})

	if _, err := runner.Run(context.Background(), "make a change"); err != nil {
		t.Fatalf("run: %v", err)
	}

	if tool.called {
		t.Fatal("tool should not run when approval is denied")
	}
	if approver.calls != 1 {
		t.Fatalf("unexpected approval calls: %d", approver.calls)
	}
	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	lastMessages := client.requests[1].Messages
	if len(lastMessages) == 0 || lastMessages[len(lastMessages)-1].Role != "tool" {
		t.Fatalf("expected tool message, got: %+v", lastMessages)
	}
	if got := lastMessages[len(lastMessages)-1].Content; got != "ERROR: approval denied for apply_patch" {
		t.Fatalf("unexpected tool denial content: %q", got)
	}
}

func TestSessionValidatesToolArgsBeforeApproval(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:        "call-1",
						Name:      "apply_patch",
						Arguments: json.RawMessage(`{"patch":`),
					},
				},
			},
			{Content: "done"},
		},
	}
	tool := &fakeTool{name: "apply_patch", validateErr: fmt.Errorf("decode args: unexpected end of JSON input")}
	approver := &fakeApprover{}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
		Tools:    []tools.Tool{tool},
		ApproverFactory: func() policy.Approver {
			return approver
		},
	})

	if _, err := runner.Run(context.Background(), "make a change"); err != nil {
		t.Fatalf("run: %v", err)
	}

	if approver.calls != 0 {
		t.Fatalf("expected malformed args to skip approval, got %d approvals", approver.calls)
	}
	if tool.called {
		t.Fatal("tool should not run when argument validation fails")
	}
	lastMessages := client.requests[1].Messages
	if got := lastMessages[len(lastMessages)-1].Content; got != "ERROR: decode args: unexpected end of JSON input" {
		t.Fatalf("unexpected validation error content: %q", got)
	}
}

func TestSessionSuppressesRepeatedDeniedToolRequests(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:        "call-1",
						Name:      "read_file",
						Arguments: json.RawMessage(`{"path":".git/config"}`),
					},
				},
			},
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:        "call-2",
						Name:      "read_file",
						Arguments: json.RawMessage(`{"path":".git/config"}`),
					},
				},
			},
			{Content: "done"},
		},
	}
	checkCalls := 0
	baseTool := &fakeTool{name: "read_file"}
	guardedTool := tools.WithSpec(baseTool, tools.Spec{
		Checker: tools.PermissionCheckerFunc(func(_ context.Context, _ json.RawMessage) (tools.PermissionDecision, error) {
			checkCalls++
			return tools.PermissionDecision{
				Outcome: tools.PermissionDeny,
				Code:    tools.PermissionCodeProtectedPath,
			}, nil
		}),
	})

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
		Tools:    []tools.Tool{guardedTool},
	})

	if _, err := runner.Run(context.Background(), "inspect protected file"); err != nil {
		t.Fatalf("run: %v", err)
	}

	if checkCalls != 1 {
		t.Fatalf("expected one permission check, got %d", checkCalls)
	}
	if baseTool.called {
		t.Fatal("tool should not run when permission check denies it")
	}
	lastMessages := client.requests[2].Messages
	if got := lastMessages[len(lastMessages)-1].Content; !strings.Contains(got, "repeated attempt was blocked") {
		t.Fatalf("unexpected repeated denial content: %q", got)
	}
}

func TestSessionCompactsHistoryIntoSystemSummary(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "answer one"},
			{Content: "answer two"},
			{Content: "answer three"},
		},
	}

	runner := New(Config{
		RootDir:            ".",
		MaxSteps:           4,
		MaxHistoryMessages: 2,
		Client:             client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "question one"); err != nil {
		t.Fatalf("turn one: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "question two"); err != nil {
		t.Fatalf("turn two: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "question three"); err != nil {
		t.Fatalf("turn three: %v", err)
	}

	if len(client.requests) != 3 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	if got := client.requests[2].SystemPrompt; !strings.Contains(got, "Earlier conversation summary:") {
		t.Fatalf("expected compaction summary, got: %s", got)
	}
	if len(session.messages) != 2 {
		t.Fatalf("expected compacted message count, got: %d", len(session.messages))
	}
	report := session.LastContextReport()
	if report == nil || !report.Changed() || report.Stage == contextmgr.WaterlineNormal {
		t.Fatalf("expected context report after compaction, got %+v", report)
	}
}

func TestSessionCompactionPromotesStableFactsIntoMemoizedPrompt(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "收到，会保持中文输出。"},
			{Content: "继续处理。"},
			{Content: "done"},
		},
	}

	runner := New(Config{
		RootDir:            ".",
		MaxSteps:           4,
		MaxHistoryMessages: 2,
		Client:             client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "用中文"); err != nil {
		t.Fatalf("turn one: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "继续实现"); err != nil {
		t.Fatalf("turn two: %v", err)
	}
	if _, err := session.RunTurn(context.Background(), "再继续"); err != nil {
		t.Fatalf("turn three: %v", err)
	}

	got := client.requests[2].SystemPrompt
	if !strings.Contains(got, "Stable session facts:") {
		t.Fatalf("expected stable facts in system prompt, got: %s", got)
	}
	if !strings.Contains(got, "Prefer Simplified Chinese for user-facing output.") {
		t.Fatalf("expected language stable fact in system prompt, got: %s", got)
	}
}

func TestSystemPromptIncludesLanguageInstruction(t *testing.T) {
	runner := New(Config{
		RootDir:                   ".",
		MaxSteps:                  4,
		Client:                    &fakeClient{},
		OutputLanguageInstruction: "Respond in Simplified Chinese.",
	})

	if got := runner.systemPrompt(); !strings.Contains(got, "Respond in Simplified Chinese.") {
		t.Fatalf("missing language instruction: %s", got)
	}
}

func TestPromptLayerForSystemAddition(t *testing.T) {
	tests := map[string]promptLayer{
		"skills":                promptLayerMemoized,
		"conversation_summary":  promptLayerMemoized,
		"memoized:workspace":    promptLayerMemoized,
		"session:shared_notes":  promptLayerMemoized,
		"turn:workspace_status": promptLayerVolatile,
		"volatile:approval":     promptLayerVolatile,
		"workspace_status":      promptLayerVolatile,
	}

	for key, want := range tests {
		if got := promptLayerForSystemAddition(key); got != want {
			t.Fatalf("unexpected layer for %q: got=%v want=%v", key, got, want)
		}
	}
}

func TestSystemPromptMentionsClarificationTooling(t *testing.T) {
	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &fakeClient{},
	})

	got := runner.systemPrompt()
	if !strings.Contains(got, "ask_user_input") {
		t.Fatalf("missing ask_user_input guidance: %s", got)
	}
	if !strings.Contains(got, "ask_user_choice") {
		t.Fatalf("missing ask_user_choice guidance: %s", got)
	}
	if !strings.Contains(got, "delegate_read_only") {
		t.Fatalf("missing delegate_read_only guidance: %s", got)
	}
}

func TestSessionSnapshotCanBeRestored(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "first answer"},
			{Content: "second answer"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	session.SetSystemAddition("skills", "## Skill: backend-review")
	if _, err := session.RunTurn(context.Background(), "first question"); err != nil {
		t.Fatalf("first turn: %v", err)
	}

	snapshot := session.Snapshot()
	restored := runner.NewSessionFromState(snapshot)
	if _, err := restored.RunTurn(context.Background(), "second question"); err != nil {
		t.Fatalf("second turn: %v", err)
	}

	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	second := client.requests[1]
	if len(second.Messages) != 3 {
		t.Fatalf("expected restored history, got %d messages", len(second.Messages))
	}
	if !strings.Contains(second.SystemPrompt, "## Skill: backend-review") {
		t.Fatalf("expected restored system addition, got: %s", second.SystemPrompt)
	}
}

func TestSessionTracksUsageAndPersistsIt(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				Content: "first answer",
				Usage:   llm.Usage{InputTokens: 10, OutputTokens: 3, TotalTokens: 13},
			},
			{
				Content: "second answer",
				Usage:   llm.Usage{InputTokens: 8, OutputTokens: 2, TotalTokens: 10},
			},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "first question"); err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if got := session.LastTurnUsage(); got.TotalTokens != 13 {
		t.Fatalf("unexpected first turn usage: %+v", got)
	}
	if got := session.CumulativeUsage(); got.TotalTokens != 13 {
		t.Fatalf("unexpected cumulative usage after first turn: %+v", got)
	}

	snapshot := session.Snapshot()
	restored := runner.NewSessionFromState(snapshot)
	if got := restored.CumulativeUsage(); got.TotalTokens != 13 {
		t.Fatalf("unexpected restored cumulative usage: %+v", got)
	}

	if _, err := restored.RunTurn(context.Background(), "second question"); err != nil {
		t.Fatalf("second turn: %v", err)
	}
	if got := restored.LastTurnUsage(); got.TotalTokens != 10 {
		t.Fatalf("unexpected second turn usage: %+v", got)
	}
	if got := restored.CumulativeUsage(); got.TotalTokens != 23 {
		t.Fatalf("unexpected cumulative usage after second turn: %+v", got)
	}
}

func TestSessionEmitsEventsForTurnsAndTools(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				Usage: llm.Usage{InputTokens: 5, OutputTokens: 1, TotalTokens: 6},
				ToolCalls: []llm.ToolCall{
					{
						ID:        "call-1",
						Name:      "list_files",
						Arguments: json.RawMessage(`{"path":"."}`),
					},
				},
			},
			{
				Content: "done",
				Usage:   llm.Usage{InputTokens: 4, OutputTokens: 2, TotalTokens: 6},
			},
		},
	}
	sink := &fakeEventSink{}

	runner := New(Config{
		RootDir:   ".",
		MaxSteps:  4,
		Client:    client,
		Tools:     []tools.Tool{&fakeTool{name: "list_files"}},
		EventSink: sink,
	})

	if _, err := runner.Run(context.Background(), "inspect repo"); err != nil {
		t.Fatalf("run: %v", err)
	}

	if len(sink.events) != 7 {
		t.Fatalf("expected 7 events, got %d", len(sink.events))
	}
	if sink.events[0].Type != "user_turn" {
		t.Fatalf("unexpected first event: %+v", sink.events[0])
	}
	if sink.events[1].Type != "model_response" || sink.events[1].Usage == nil || sink.events[1].Usage.TotalTokens != 6 {
		t.Fatalf("unexpected model_response event: %+v", sink.events[1])
	}
	if sink.events[2].Type != "tool_call" || sink.events[2].ToolName != "list_files" {
		t.Fatalf("unexpected tool_call event: %+v", sink.events[2])
	}
	if sink.events[3].Type != "tool_result" || sink.events[3].Content != "ok" {
		t.Fatalf("unexpected tool_result event: %+v", sink.events[3])
	}
	if sink.events[4].Type != "model_response" || sink.events[4].Usage == nil || sink.events[4].Usage.TotalTokens != 6 {
		t.Fatalf("unexpected second model_response event: %+v", sink.events[4])
	}
	if sink.events[5].Type != "assistant_response" || sink.events[5].Content != "done" {
		t.Fatalf("unexpected assistant_response event: %+v", sink.events[5])
	}
	if sink.events[6].Type != "turn_complete" || sink.events[6].Usage == nil || sink.events[6].Usage.TotalTokens != 12 {
		t.Fatalf("unexpected turn_complete event: %+v", sink.events[6])
	}
}

func TestSessionStreamsAssistantResponseEvents(t *testing.T) {
	client := &fakeStreamingClient{
		chunks: [][]string{
			{"hello", " world"},
		},
		responses: []llm.Response{
			{
				Content: "hello world",
				Usage:   llm.Usage{InputTokens: 4, OutputTokens: 2, TotalTokens: 6},
			},
		},
	}
	sink := &fakeEventSink{}

	runner := New(Config{
		RootDir:         ".",
		MaxSteps:        4,
		EnableStreaming: true,
		Client:          client,
		EventSink:       sink,
	})

	if _, err := runner.Run(context.Background(), "stream this"); err != nil {
		t.Fatalf("run: %v", err)
	}

	var types []string
	for _, event := range sink.events {
		types = append(types, event.Type)
	}
	expected := []string{
		"user_turn",
		"assistant_stream_start",
		"assistant_stream_delta",
		"assistant_stream_delta",
		"assistant_stream_end",
		"model_response",
		"assistant_response",
		"turn_complete",
	}
	if strings.Join(types, ",") != strings.Join(expected, ",") {
		t.Fatalf("unexpected event sequence: %v", types)
	}
	if sink.events[2].Content != "hello" || sink.events[3].Content != " world" {
		t.Fatalf("unexpected stream chunks: %+v", sink.events)
	}
}

func TestSessionPlanOnlyStoresPendingPlan(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码\n3. 运行测试"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	result, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败")
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}

	if result != "1. 检查仓库\n2. 修改代码\n3. 运行测试" {
		t.Fatalf("unexpected plan result: %q", result)
	}
	if session.pendingPlan == nil || len(session.pendingPlan.Steps) != 3 {
		t.Fatalf("expected pending plan, got %+v", session.pendingPlan)
	}
	if len(client.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	if len(session.messages) == 0 || session.messages[len(session.messages)-1].Content != result {
		t.Fatalf("expected plan to be kept in history, got %+v", session.messages)
	}
}

func TestSessionExecutesPendingPlan(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码"},
			{Content: "已完成检查"},
			{Content: "已完成修改"},
			{Content: "修复完成"},
		},
	}
	sink := &fakeEventSink{}

	runner := New(Config{
		RootDir:   ".",
		MaxSteps:  4,
		Client:    client,
		EventSink: sink,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("plan turn: %v", err)
	}

	result, err := session.RunTurn(context.Background(), "按计划执行")
	if err != nil {
		t.Fatalf("execute plan turn: %v", err)
	}

	if result != "修复完成" {
		t.Fatalf("unexpected execution result: %q", result)
	}
	if session.pendingPlan != nil {
		t.Fatalf("expected pending plan to be cleared, got %+v", session.pendingPlan)
	}
	if len(client.requests) != 4 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	var types []string
	for _, event := range sink.events {
		types = append(types, event.Type)
	}
	joined := strings.Join(types, ",")
	for _, want := range []string{"plan_created", "plan_step_started", "plan_step_completed", "assistant_response"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing event %q in %q", want, joined)
		}
	}
}

func TestSessionSnapshotRestoresPendingPlan(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码"},
			{Content: "已完成检查"},
			{Content: "已完成修改"},
			{Content: "修复完成"},
		},
	}

	runner := New(Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("plan turn: %v", err)
	}

	restored := runner.NewSessionFromState(session.Snapshot())
	result, err := restored.RunTurn(context.Background(), "按计划执行")
	if err != nil {
		t.Fatalf("execute restored plan: %v", err)
	}
	if result != "修复完成" {
		t.Fatalf("unexpected restored execution result: %q", result)
	}
}

func TestSessionDelegatesReadOnlySubtaskThroughIsolatedAgent(t *testing.T) {
	client := &fakeClient{
		responses: []llm.Response{
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:   "delegate-1",
						Name: readOnlyDelegateToolName,
						Arguments: json.RawMessage(`{
							"task":"先只读检查仓库结构并总结",
							"deliverable":"给父任务一个简短总结"
						}`),
					},
				},
			},
			{
				ToolCalls: []llm.ToolCall{
					{
						ID:        "list-1",
						Name:      "list_files",
						Arguments: json.RawMessage(`{"path":".","max_depth":1}`),
					},
				},
			},
			{Content: "仓库里主要有 cmd/ 和 internal/ 两个目录。"},
			{Content: "done"},
		},
	}
	listTool := &fakeTool{name: "list_files"}
	sink := &fakeEventSink{}

	runner := New(Config{
		RootDir:   ".",
		MaxSteps:  4,
		Client:    client,
		Tools:     []tools.Tool{listTool, &fakeTool{name: "apply_patch"}},
		EventSink: sink,
	})

	result, err := runner.Run(context.Background(), "检查仓库")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result != "done" {
		t.Fatalf("unexpected final result: %q", result)
	}
	if !listTool.called {
		t.Fatal("expected delegated child agent to call list_files")
	}
	if len(client.requests) != 4 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	childReq := client.requests[1]
	if !strings.Contains(childReq.SystemPrompt, "Delegated subtask contract:") {
		t.Fatalf("expected delegated contract in child prompt, got: %s", childReq.SystemPrompt)
	}
	if hasToolDefNamed(childReq.Tools, readOnlyDelegateToolName) {
		t.Fatalf("child request should not expose recursive delegate tool: %+v", childReq.Tools)
	}
	if hasToolDefNamed(childReq.Tools, "apply_patch") {
		t.Fatalf("child request should not expose mutating tool: %+v", childReq.Tools)
	}

	parentFollowup := client.requests[3]
	lastMessage := parentFollowup.Messages[len(parentFollowup.Messages)-1].Content
	if !strings.Contains(lastMessage, "Sub-agent summary:") {
		t.Fatalf("expected parent to receive sub-agent summary, got: %q", lastMessage)
	}
	types := joinedEventTypes(sink.events)
	for _, want := range []string{"delegate_started", "delegate_completed"} {
		if !strings.Contains(types, want) {
			t.Fatalf("missing event %q in %q", want, types)
		}
	}
}

func TestSessionReadOnlyDelegateRespectsCancellation(t *testing.T) {
	client := &blockingDelegateClient{
		first: llm.Response{
			ToolCalls: []llm.ToolCall{
				{
					ID:        "delegate-1",
					Name:      readOnlyDelegateToolName,
					Arguments: json.RawMessage(`{"task":"只读检查仓库"}`),
				},
			},
		},
		childStarted: make(chan struct{}),
	}
	sink := &fakeEventSink{}

	runner := New(Config{
		RootDir:   ".",
		MaxSteps:  4,
		Client:    client,
		Tools:     []tools.Tool{&fakeTool{name: "list_files"}},
		EventSink: sink,
	})

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-client.childStarted
		cancel()
	}()

	if _, err := runner.Run(ctx, "检查仓库"); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	types := joinedEventTypes(sink.events)
	if !strings.Contains(types, "delegate_cancelled") {
		t.Fatalf("expected delegate_cancelled event, got %q", types)
	}
	if strings.Contains(types, "delegate_failed") {
		t.Fatalf("did not expect delegate_failed event on cancellation, got %q", types)
	}
}

type fakeClient struct {
	responses []llm.Response
	requests  []llm.Request
}

func (c *fakeClient) Create(_ context.Context, req llm.Request) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	return resp, nil
}

type fakeStreamingClient struct {
	responses []llm.Response
	requests  []llm.Request
	chunks    [][]string
}

func (c *fakeStreamingClient) Create(_ context.Context, req llm.Request) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	return resp, nil
}

func (c *fakeStreamingClient) CreateStream(_ context.Context, req llm.Request, onChunk func(llm.StreamChunk) error) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if len(c.chunks) > 0 {
		for _, chunk := range c.chunks[0] {
			if err := onChunk(llm.StreamChunk{Content: chunk}); err != nil {
				return llm.Response{}, err
			}
		}
		c.chunks = c.chunks[1:]
	}
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	return resp, nil
}

type fakeApprover struct {
	calls int
	err   error
}

func (a *fakeApprover) Approve(_ context.Context, _ policy.Request) error {
	a.calls++
	return a.err
}

type fakeTool struct {
	name        string
	called      bool
	validateErr error
}

func (t *fakeTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:       t.name,
		JSONSchema: map[string]any{"type": "object"},
	}
}

func (t *fakeTool) Call(_ context.Context, _ json.RawMessage) (string, error) {
	t.called = true
	return "ok", nil
}

func (t *fakeTool) ValidateArgs(_ json.RawMessage) error {
	return t.validateErr
}

type fakeEventSink struct {
	events []Event
}

func (s *fakeEventSink) WriteEvent(event Event) error {
	s.events = append(s.events, event)
	return nil
}

type blockingDelegateClient struct {
	first        llm.Response
	requests     []llm.Request
	childStarted chan struct{}
}

func (c *blockingDelegateClient) Create(ctx context.Context, req llm.Request) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if len(c.requests) == 1 {
		if c.childStarted == nil {
			c.childStarted = make(chan struct{})
		}
		return c.first, nil
	}
	if len(c.requests) == 2 && c.childStarted != nil {
		close(c.childStarted)
		c.childStarted = nil
	}
	<-ctx.Done()
	return llm.Response{}, ctx.Err()
}

func joinedEventTypes(events []Event) string {
	var parts []string
	for _, event := range events {
		parts = append(parts, event.Type)
	}
	return strings.Join(parts, ",")
}

func hasToolDefNamed(defs []llm.ToolDef, name string) bool {
	for _, def := range defs {
		if def.Name == name {
			return true
		}
	}
	return false
}
