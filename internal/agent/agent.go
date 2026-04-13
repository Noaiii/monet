package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"monet/internal/contextmgr"
	"monet/internal/i18n"
	"monet/internal/llm"
	"monet/internal/policy"
	"monet/internal/tools"
)

type Config struct {
	RootDir                   string
	MaxSteps                  int
	MaxHistoryMessages        int
	OutputLanguageInstruction string
	Messages                  i18n.Messages
	EnableStreaming           bool
	Client                    llm.Client
	Tools                     []tools.Tool
	ApproverFactory           policy.Factory
	EventSink                 EventSink
}

type Agent struct {
	rootDir                   string
	maxSteps                  int
	contextManager            *contextmgr.Manager
	outputLanguageInstruction string
	messages                  i18n.Messages
	enableStreaming           bool
	client                    llm.Client
	tools                     map[string]tools.Tool
	toolDefs                  []llm.ToolDef
	approverFactory           policy.Factory
	eventSink                 EventSink
}

func New(cfg Config) *Agent {
	toolMap := make(map[string]tools.Tool, len(cfg.Tools))
	toolDefs := make([]llm.ToolDef, 0, len(cfg.Tools)+1)

	for _, tool := range cfg.Tools {
		def := tool.Definition()
		toolMap[def.Name] = tool
		toolDefs = append(toolDefs, def)
	}
	toolDefs = append(toolDefs, readOnlyDelegateToolDef)

	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 8
	}

	return &Agent{
		rootDir:                   cfg.RootDir,
		maxSteps:                  maxSteps,
		contextManager:            contextmgr.New(cfg.MaxHistoryMessages),
		outputLanguageInstruction: strings.TrimSpace(cfg.OutputLanguageInstruction),
		messages:                  cfg.Messages,
		enableStreaming:           cfg.EnableStreaming,
		client:                    cfg.Client,
		tools:                     toolMap,
		toolDefs:                  toolDefs,
		approverFactory:           cfg.ApproverFactory,
		eventSink:                 cfg.EventSink,
	}
}

func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	return a.NewSession().RunTurn(ctx, prompt)
}

func (a *Agent) RootDir() string {
	if a == nil {
		return ""
	}
	return a.rootDir
}

type Session struct {
	agent               *Agent
	messages            []llm.Message
	systemAdditionOrder []string
	systemAdditions     map[string]string
	pendingPlan         *ExecutionPlan
	taskBrief           *TaskBrief
	lastContextReport   *contextmgr.Report
	approver            policy.Approver
	lastTurnUsage       llm.Usage
	cumulativeUsage     llm.Usage
	blockedToolCalls    map[string]string
	turn                int
}

type SessionState struct {
	Messages            []llm.Message      `json:"messages"`
	SystemAdditionOrder []string           `json:"system_addition_order"`
	SystemAdditions     map[string]string  `json:"system_additions"`
	PendingPlan         *ExecutionPlan     `json:"pending_plan,omitempty"`
	TaskBrief           *TaskBrief         `json:"task_brief,omitempty"`
	LastContextReport   *contextmgr.Report `json:"last_context_report,omitempty"`
	CumulativeUsage     llm.Usage          `json:"cumulative_usage,omitempty"`
}

type Event struct {
	Time            time.Time       `json:"time"`
	Type            string          `json:"type"`
	Turn            int             `json:"turn,omitempty"`
	Step            int             `json:"step,omitempty"`
	Content         string          `json:"content,omitempty"`
	Plan            string          `json:"plan,omitempty"`
	ToolName        string          `json:"tool_name,omitempty"`
	ToolCallID      string          `json:"tool_call_id,omitempty"`
	ToolArgs        json.RawMessage `json:"tool_args,omitempty"`
	Error           string          `json:"error,omitempty"`
	Usage           *llm.Usage      `json:"usage,omitempty"`
	CumulativeUsage *llm.Usage      `json:"cumulative_usage,omitempty"`
	PlanIndex       int             `json:"plan_index,omitempty"`
	PlanTotal       int             `json:"plan_total,omitempty"`
	PlanState       *ExecutionPlan  `json:"plan_state,omitempty"`
}

type EventSink interface {
	WriteEvent(Event) error
}

type promptLayer int

const (
	promptLayerMemoized promptLayer = iota + 1
	promptLayerVolatile
)

const readOnlyDelegateToolName = "delegate_read_only"

var readOnlyDelegateToolDef = llm.ToolDef{
	Name:        readOnlyDelegateToolName,
	Description: "Delegate a low-risk read-only subtask for repository exploration, summarization, or option comparison. Do not use it for edits, shell writes, or any action that changes the workspace.",
	JSONSchema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"task": map[string]any{
				"type":        "string",
				"description": "The read-only subtask the delegated agent should complete.",
			},
			"deliverable": map[string]any{
				"type":        "string",
				"description": "Optional hint describing the concise output format the parent agent needs.",
			},
		},
		"required": []string{"task"},
	},
}

type promptSection struct {
	Title string
	Note  string
	Body  string
}

func (a *Agent) NewSession() *Session {
	return &Session{
		agent:               a,
		messages:            nil,
		systemAdditionOrder: nil,
		systemAdditions:     make(map[string]string),
		approver:            a.newApprover(),
		blockedToolCalls:    make(map[string]string),
	}
}

func (a *Agent) NewSessionFromState(state SessionState) *Session {
	session := a.NewSession()
	session.messages = cloneMessages(state.Messages)
	session.systemAdditionOrder = append([]string(nil), state.SystemAdditionOrder...)
	session.systemAdditions = cloneStringMap(state.SystemAdditions)
	session.taskBrief = cloneTaskBrief(state.TaskBrief)
	session.lastContextReport = contextmgrCloneReport(state.LastContextReport)
	session.SetPendingPlan(state.PendingPlan)
	session.cumulativeUsage = state.CumulativeUsage
	if session.systemAdditions == nil {
		session.systemAdditions = make(map[string]string)
	}
	return session
}

func (s *Session) RunTurn(ctx context.Context, prompt string) (string, error) {
	if s == nil || s.agent == nil {
		return "", fmt.Errorf("session is nil")
	}
	if s.agent.client == nil {
		return "", fmt.Errorf("client is nil")
	}
	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("prompt is empty")
	}

	intent := detectPlanIntent(prompt, s.pendingPlan != nil)
	s.PrimeTaskBrief(prompt)
	s.blockedToolCalls = make(map[string]string)
	s.turn++
	s.recordEvent(Event{
		Type:    "user_turn",
		Turn:    s.turn,
		Content: prompt,
	})

	messages := append([]llm.Message{}, s.messages...)
	messages = append(messages, llm.Message{
		Role:    "user",
		Content: prompt,
	})

	result, nextMessages, turnUsage, err := s.runTurnWithPlanning(ctx, prompt, messages, s.systemPrompt(), intent)
	s.lastTurnUsage = turnUsage
	if !turnUsage.IsZero() {
		s.cumulativeUsage = s.cumulativeUsage.Add(turnUsage)
	}
	if err != nil {
		ensureTaskBrief(&s.taskBrief).recordFailure(err)
		s.recordEvent(Event{
			Type:            "turn_error",
			Turn:            s.turn,
			Error:           err.Error(),
			Content:         s.planProgressSummary(),
			Usage:           usagePtr(turnUsage),
			CumulativeUsage: usagePtr(s.cumulativeUsage),
			PlanState:       cloneExecutionPlan(s.pendingPlan),
		})
		return "", err
	}

	s.messages = nextMessages
	if s.taskBrief != nil {
		s.taskBrief.clearRisks()
		if shouldRecordTaskProgress(intent, result) {
			s.taskBrief.recordProgress(result)
		}
		if s.pendingPlan == nil {
			s.taskBrief.syncPlan(nil)
		}
	}
	s.compactHistory()
	s.recordEvent(Event{
		Type:            "turn_complete",
		Turn:            s.turn,
		Usage:           usagePtr(turnUsage),
		CumulativeUsage: usagePtr(s.cumulativeUsage),
	})
	return result, nil
}

func (s *Session) SetSystemAddition(key, addition string) {
	if s == nil {
		return
	}
	key = strings.TrimSpace(key)
	addition = strings.TrimSpace(addition)

	if key == "" {
		key = addition
	}

	if _, ok := s.systemAdditions[key]; ok {
		if addition == "" {
			delete(s.systemAdditions, key)
			s.removeSystemAdditionKey(key)
			return
		}
		s.systemAdditions[key] = addition
		return
	}

	if addition == "" {
		return
	}

	s.systemAdditionOrder = append(s.systemAdditionOrder, key)
	s.systemAdditions[key] = addition
}

func (s *Session) ClearSystemAddition(key string) {
	if s == nil {
		return
	}
	s.SetSystemAddition(key, "")
}

func (s *Session) Snapshot() SessionState {
	if s == nil {
		return SessionState{}
	}
	return SessionState{
		Messages:            cloneMessages(s.messages),
		SystemAdditionOrder: append([]string(nil), s.systemAdditionOrder...),
		SystemAdditions:     cloneStringMap(s.systemAdditions),
		PendingPlan:         cloneExecutionPlan(s.pendingPlan),
		TaskBrief:           cloneTaskBrief(s.taskBrief),
		LastContextReport:   contextmgrCloneReport(s.lastContextReport),
		CumulativeUsage:     s.cumulativeUsage,
	}
}

func (s *Session) systemPrompt() string {
	base := s.agent.systemPrompt()
	if len(s.systemAdditions) == 0 && strings.TrimSpace(renderTaskBrief(s.taskBrief)) == "" {
		return base
	}

	var memoizedAdditions []string
	var volatileAdditions []string
	for _, key := range s.systemAdditionOrder {
		addition, ok := s.systemAdditions[key]
		if ok && strings.TrimSpace(addition) != "" {
			switch promptLayerForSystemAddition(key) {
			case promptLayerMemoized:
				memoizedAdditions = append(memoizedAdditions, addition)
			case promptLayerVolatile:
				volatileAdditions = append(volatileAdditions, addition)
			}
		}
	}

	if rendered := renderTaskBrief(s.taskBrief); rendered != "" {
		volatileAdditions = append([]string{rendered}, volatileAdditions...)
	}

	if len(memoizedAdditions) == 0 && len(volatileAdditions) == 0 {
		return base
	}

	return strings.Join(filterNonEmptyStrings(
		base,
		renderPromptSection(promptSection{
			Title: "Session memory and reusable context",
			Note:  "This section changes infrequently across turns. Reuse it when still valid to preserve prompt-cache efficiency.",
			Body:  strings.Join(memoizedAdditions, "\n\n"),
		}),
		renderPromptSection(promptSection{
			Title: "Current task and volatile runtime context",
			Note:  "This section can change every turn. Prefer it over stale summaries when they conflict.",
			Body:  strings.Join(volatileAdditions, "\n\n"),
		}),
	), "\n\n")
}

func (s *Session) removeSystemAdditionKey(target string) {
	var next []string
	for _, key := range s.systemAdditionOrder {
		if key != target {
			next = append(next, key)
		}
	}
	s.systemAdditionOrder = next
}

func (s *Session) compactHistory() {
	if s == nil || s.agent == nil || s.agent.contextManager == nil {
		return
	}

	summary, stableFacts, kept, report := s.agent.contextManager.CompactWithArtifacts(
		s.systemAdditions["conversation_summary"],
		s.systemAdditions["session:stable_facts"],
		s.messages,
	)
	s.lastContextReport = contextmgrCloneReport(&report)
	if strings.TrimSpace(summary) == "" {
		s.ClearSystemAddition("conversation_summary")
	} else {
		s.SetSystemAddition("conversation_summary", summary)
	}
	if strings.TrimSpace(stableFacts) == "" {
		s.ClearSystemAddition("session:stable_facts")
	} else {
		s.SetSystemAddition("session:stable_facts", stableFacts)
	}

	s.messages = kept
}

func (s *Session) LastTurnUsage() llm.Usage {
	if s == nil {
		return llm.Usage{}
	}
	return s.lastTurnUsage
}

func (s *Session) CumulativeUsage() llm.Usage {
	if s == nil {
		return llm.Usage{}
	}
	return s.cumulativeUsage
}

func (s *Session) PendingPlan() *ExecutionPlan {
	if s == nil {
		return nil
	}
	return cloneExecutionPlan(s.pendingPlan)
}

func (s *Session) TaskBrief() *TaskBrief {
	if s == nil {
		return nil
	}
	return cloneTaskBrief(s.taskBrief)
}

func (s *Session) LastContextReport() *contextmgr.Report {
	if s == nil {
		return nil
	}
	return contextmgrCloneReport(s.lastContextReport)
}

// SetTaskBrief replaces the session's durable task summary snapshot.
func (s *Session) SetTaskBrief(brief *TaskBrief) {
	if s == nil {
		return
	}
	s.taskBrief = cloneTaskBrief(brief)
	if s.pendingPlan != nil || s.taskBrief != nil {
		ensureTaskBrief(&s.taskBrief).syncPlan(s.pendingPlan)
	}
}

// RecordTaskDecision appends a durable user-confirmed decision to the current
// long-task brief so later turns keep following the same chosen direction.
func (s *Session) RecordTaskDecision(note string) {
	if s == nil {
		return
	}
	ensureTaskBrief(&s.taskBrief).recordDecision(note)
}

// ClearTaskRisks removes stale blocker information before a resumed or retried
// attempt starts so /status reflects the current attempt instead of the last
// failure.
func (s *Session) ClearTaskRisks() {
	if s == nil || s.taskBrief == nil {
		return
	}
	s.taskBrief.clearRisks()
}

func (s *Session) ClearPendingPlan() {
	if s == nil {
		return
	}
	s.pendingPlan = nil
	if s.taskBrief != nil {
		s.taskBrief.syncPlan(nil)
	}
}

// SetPendingPlan replaces the session's recoverable execution plan snapshot.
func (s *Session) SetPendingPlan(plan *ExecutionPlan) {
	if s == nil {
		return
	}
	s.pendingPlan = cloneExecutionPlan(plan)
	if s.pendingPlan != nil || s.taskBrief != nil {
		ensureTaskBrief(&s.taskBrief).syncPlan(s.pendingPlan)
	}
}

func (s *Session) SkipNextPendingPlanStep() (ExecutionPlanStep, error) {
	if s == nil || s.pendingPlan == nil || len(s.pendingPlan.Steps) == 0 {
		return ExecutionPlanStep{}, fmt.Errorf("no pending plan")
	}

	index := nextPendingPlanStep(s.pendingPlan)
	if index >= len(s.pendingPlan.Steps) {
		return ExecutionPlanStep{}, fmt.Errorf("no pending step to skip")
	}

	s.pendingPlan.Steps[index].Status = planStatusSkipped
	s.pendingPlan.Steps[index].Summary = "skipped by user"
	if s.taskBrief != nil {
		s.taskBrief.syncPlan(s.pendingPlan)
	}
	return s.pendingPlan.Steps[index], nil
}

func (s *Session) MovePendingPlanStep(from, to int) error {
	if s == nil || s.pendingPlan == nil || len(s.pendingPlan.Steps) == 0 {
		return fmt.Errorf("no pending plan")
	}
	if from < 1 || from > len(s.pendingPlan.Steps) || to < 1 || to > len(s.pendingPlan.Steps) {
		return fmt.Errorf("step index out of range")
	}
	if from == to {
		return nil
	}

	from--
	to--
	step := s.pendingPlan.Steps[from]
	steps := append([]ExecutionPlanStep(nil), s.pendingPlan.Steps...)
	steps = append(steps[:from], steps[from+1:]...)
	if to >= len(steps) {
		steps = append(steps, step)
	} else {
		steps = append(steps[:to], append([]ExecutionPlanStep{step}, steps[to:]...)...)
	}
	s.pendingPlan.Steps = steps
	s.pendingPlan.Raw = RenderExecutionPlan(s.pendingPlan)
	if s.taskBrief != nil {
		s.taskBrief.syncPlan(s.pendingPlan)
	}
	return nil
}

func (s *Session) PrimeTaskBrief(prompt string) {
	if s == nil {
		return
	}
	ensureTaskBrief(&s.taskBrief).prime(prompt, s.pendingPlan != nil, detectPlanIntent(prompt, s.pendingPlan != nil))
	if s.pendingPlan != nil {
		s.taskBrief.syncPlan(s.pendingPlan)
	}
}

func (s *Session) runTurnWithPlanning(ctx context.Context, prompt string, messages []llm.Message, systemPrompt string, intent planIntent) (string, []llm.Message, llm.Usage, error) {
	if !intent.enabled {
		return s.runWithMessages(ctx, messages, systemPrompt, runOptions{
			AllowStreaming:        s.agent.enableStreaming,
			EmitAssistantResponse: true,
		})
	}

	if intent.executeExisting && s.pendingPlan != nil {
		return s.executePlan(ctx, messages, systemPrompt, cloneExecutionPlan(s.pendingPlan))
	}

	plan, usage, err := s.generatePlan(ctx, messages, systemPrompt)
	if err != nil {
		if intent.explicit {
			return "", nil, usage, err
		}
		result, nextMessages, execUsage, execErr := s.runWithMessages(ctx, messages, systemPrompt, runOptions{
			AllowStreaming:        s.agent.enableStreaming,
			EmitAssistantResponse: true,
		})
		return result, nextMessages, usage.Add(execUsage), execErr
	}

	if len(plan.Steps) < 2 && !intent.explicit {
		result, nextMessages, execUsage, execErr := s.runWithMessages(ctx, messages, systemPrompt, runOptions{
			AllowStreaming:        s.agent.enableStreaming,
			EmitAssistantResponse: true,
		})
		return result, nextMessages, usage.Add(execUsage), execErr
	}

	plannedMessages := append(messages, llm.Message{
		Role:    "assistant",
		Content: plan.Raw,
	})
	s.SetPendingPlan(plan)

	if intent.planOnly {
		return plan.Raw, plannedMessages, usage, nil
	}

	result, nextMessages, execUsage, execErr := s.executePlan(ctx, plannedMessages, systemPrompt, cloneExecutionPlan(plan))
	return result, nextMessages, usage.Add(execUsage), execErr
}

func (s *Session) runWithMessages(ctx context.Context, messages []llm.Message, systemPrompt string, options runOptions) (string, []llm.Message, llm.Usage, error) {
	if s.agent.client == nil {
		return "", nil, llm.Usage{}, fmt.Errorf("client is nil")
	}

	totalUsage := llm.Usage{}
	for step := 0; step < s.agent.maxSteps; step++ {
		req := llm.Request{
			SystemPrompt: systemPrompt,
			Messages:     messages,
			Tools:        s.agent.toolDefs,
		}
		var (
			resp llm.Response
			err  error
		)
		if options.AllowStreaming {
			if streamingClient, ok := s.agent.client.(llm.StreamingClient); ok {
				resp, err = s.streamModelResponse(ctx, streamingClient, req, step+1)
			} else {
				resp, err = s.agent.client.Create(ctx, req)
			}
		} else {
			resp, err = s.agent.client.Create(ctx, req)
		}
		if err != nil {
			return "", nil, totalUsage, err
		}
		totalUsage = totalUsage.Add(resp.Usage)
		s.recordEvent(Event{
			Type:  "model_response",
			Turn:  s.turn,
			Step:  step + 1,
			Usage: usagePtr(resp.Usage),
		})

		if len(resp.ToolCalls) == 0 {
			if strings.TrimSpace(resp.Content) == "" {
				return "", nil, totalUsage, fmt.Errorf("model returned an empty final response")
			}
			messages = append(messages, llm.Message{
				Role:    "assistant",
				Content: resp.Content,
			})
			if options.EmitAssistantResponse {
				s.recordEvent(Event{
					Type:    "assistant_response",
					Turn:    s.turn,
					Content: resp.Content,
				})
			}
			return resp.Content, messages, totalUsage, nil
		}

		messages = append(messages, llm.Message{
			Role:      "assistant",
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		for _, call := range resp.ToolCalls {
			messages = append(messages, llm.Message{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    s.executeTool(ctx, call),
			})
		}
	}

	return "", nil, totalUsage, fmt.Errorf("maximum step count exceeded (%d)", s.agent.maxSteps)
}

func (s *Session) streamModelResponse(ctx context.Context, client llm.StreamingClient, req llm.Request, step int) (llm.Response, error) {
	streamStarted := false
	streamEnded := false
	resp, err := client.CreateStream(ctx, req, func(chunk llm.StreamChunk) error {
		if strings.TrimSpace(chunk.Content) == "" && chunk.Content == "" {
			return nil
		}
		if !streamStarted {
			streamStarted = true
			s.recordEvent(Event{
				Type: "assistant_stream_start",
				Turn: s.turn,
				Step: step,
			})
		}
		s.recordEvent(Event{
			Type:    "assistant_stream_delta",
			Turn:    s.turn,
			Step:    step,
			Content: chunk.Content,
		})
		return nil
	})
	if streamStarted {
		s.recordEvent(Event{
			Type: "assistant_stream_end",
			Turn: s.turn,
			Step: step,
		})
		streamEnded = true
	}
	if err != nil {
		if streamStarted && !streamEnded {
			s.recordEvent(Event{
				Type: "assistant_stream_end",
				Turn: s.turn,
				Step: step,
			})
		}
		return llm.Response{}, err
	}
	return resp, nil
}

func (s *Session) executeTool(ctx context.Context, call llm.ToolCall) string {
	args := call.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}

	s.recordEvent(Event{
		Type:       "tool_call",
		Turn:       s.turn,
		ToolName:   call.Name,
		ToolCallID: call.ID,
		ToolArgs:   append(json.RawMessage(nil), args...),
	})

	if call.Name == readOnlyDelegateToolName {
		out, err := s.executeReadOnlyDelegate(ctx, args)
		if err != nil {
			s.recordEvent(Event{
				Type:       "tool_result",
				Turn:       s.turn,
				ToolName:   call.Name,
				ToolCallID: call.ID,
				Content:    out,
				Error:      err.Error(),
			})
			if strings.TrimSpace(out) != "" {
				return "ERROR: " + err.Error() + "\n" + out
			}
			return "ERROR: " + err.Error()
		}

		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Content:    out,
		})
		return out
	}

	tool, ok := s.agent.tools[call.Name]
	if !ok {
		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Error:      "unknown tool " + call.Name,
		})
		return "ERROR: unknown tool " + call.Name
	}

	if normalizer, ok := tool.(tools.ArgumentNormalizer); ok {
		normalized, err := normalizer.NormalizeArgs(args)
		if err != nil {
			s.recordEvent(Event{
				Type:       "tool_result",
				Turn:       s.turn,
				ToolName:   call.Name,
				ToolCallID: call.ID,
				Error:      err.Error(),
			})
			return "ERROR: " + err.Error()
		}
		args = normalized
	}

	if validator, ok := tool.(tools.ArgumentValidator); ok {
		if err := validator.ValidateArgs(args); err != nil {
			s.recordEvent(Event{
				Type:       "tool_result",
				Turn:       s.turn,
				ToolName:   call.Name,
				ToolCallID: call.ID,
				Error:      err.Error(),
			})
			return "ERROR: " + err.Error()
		}
	}

	// Cache same-turn denials after args are normalized so the model cannot keep
	// replaying an already rejected action with equivalent payload formatting.
	blockKey := blockedToolCallKey(call.Name, args)
	if blockedMessage, ok := s.blockedToolCalls[blockKey]; ok {
		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Error:      blockedMessage,
		})
		return "ERROR: " + blockedMessage
	}

	toolMeta := tools.MetadataFor(tool)
	permissionDecision, err := tools.CheckPermission(ctx, tool, args)
	if err != nil {
		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Error:      err.Error(),
		})
		return "ERROR: " + err.Error()
	}
	if permissionDecision.Outcome == tools.PermissionDeny {
		reason, _ := policy.DescribePermission(s.agent.messages, permissionDecision)
		if strings.TrimSpace(reason) == "" {
			reason = "blocked by tool permission check"
		}
		message := s.agent.messages.PermissionDenied(call.Name, reason)
		s.blockedToolCalls[blockKey] = s.agent.messages.PermissionRepeatedDenied(call.Name)
		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Error:      message,
		})
		return "ERROR: " + message
	}

	if s.approver != nil {
		if err := s.approver.Approve(ctx, policy.Request{
			ToolName:   call.Name,
			Args:       args,
			RootDir:    s.agent.rootDir,
			Metadata:   toolMeta,
			Permission: permissionDecision,
		}); err != nil {
			if policy.ShouldSuppressRetry(err) {
				s.blockedToolCalls[blockKey] = s.agent.messages.PermissionRepeatedDenied(call.Name)
			}
			s.recordEvent(Event{
				Type:       "tool_result",
				Turn:       s.turn,
				ToolName:   call.Name,
				ToolCallID: call.ID,
				Error:      err.Error(),
			})
			return "ERROR: " + err.Error()
		}
	}

	out, err := tool.Call(ctx, args)
	if err != nil {
		s.recordEvent(Event{
			Type:       "tool_result",
			Turn:       s.turn,
			ToolName:   call.Name,
			ToolCallID: call.ID,
			Content:    out,
			Error:      err.Error(),
		})
		if strings.TrimSpace(out) != "" {
			return "ERROR: " + err.Error() + "\n" + out
		}
		return "ERROR: " + err.Error()
	}

	appendTaskBriefMemoryFromTool(&s.taskBrief, call, out)
	s.recordEvent(Event{
		Type:       "tool_result",
		Turn:       s.turn,
		ToolName:   call.Name,
		ToolCallID: call.ID,
		Content:    out,
	})

	return out
}

type readOnlyDelegateRequest struct {
	Task        string `json:"task"`
	Deliverable string `json:"deliverable,omitempty"`
}

func (s *Session) executeReadOnlyDelegate(ctx context.Context, args json.RawMessage) (string, error) {
	var request readOnlyDelegateRequest
	if err := json.Unmarshal(args, &request); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	request.Task = strings.TrimSpace(request.Task)
	request.Deliverable = strings.TrimSpace(request.Deliverable)
	if request.Task == "" {
		return "", fmt.Errorf("task is required")
	}
	s.recordEvent(Event{
		Type:     "delegate_started",
		Turn:     s.turn,
		ToolName: readOnlyDelegateToolName,
		Content:  request.Task,
	})

	childAgent := s.agent.newReadOnlyDelegateAgent()
	childSession := childAgent.NewSession()
	for _, key := range s.systemAdditionOrder {
		addition := strings.TrimSpace(s.systemAdditions[key])
		if addition == "" || !shouldShareAdditionWithReadOnlyDelegate(key) {
			continue
		}
		childSession.SetSystemAddition(key, addition)
	}
	childSession.SetSystemAddition("volatile:delegate_contract", renderReadOnlyDelegateContract(request))

	result, err := childSession.RunTurn(ctx, request.Task)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.recordEvent(Event{
				Type:     "delegate_cancelled",
				Turn:     s.turn,
				ToolName: readOnlyDelegateToolName,
				Content:  request.Task,
			})
			return "", err
		}
		s.recordEvent(Event{
			Type:     "delegate_failed",
			Turn:     s.turn,
			ToolName: readOnlyDelegateToolName,
			Content:  request.Task,
			Error:    err.Error(),
		})
		return "", fmt.Errorf("read-only delegate failed: %w", err)
	}
	rendered := renderReadOnlyDelegateResult(request, result)
	s.recordEvent(Event{
		Type:     "delegate_completed",
		Turn:     s.turn,
		ToolName: readOnlyDelegateToolName,
		Content:  rendered,
	})
	return rendered, nil
}

func usagePtr(usage llm.Usage) *llm.Usage {
	if usage.IsZero() {
		return nil
	}
	copy := usage
	return &copy
}

func contextmgrCloneReport(report *contextmgr.Report) *contextmgr.Report {
	if report == nil {
		return nil
	}
	copy := *report
	return &copy
}

func (a *Agent) newApprover() policy.Approver {
	if a.approverFactory == nil {
		return nil
	}
	return a.approverFactory()
}

func (a *Agent) newReadOnlyDelegateAgent() *Agent {
	subTools := make(map[string]tools.Tool)
	subDefs := make([]llm.ToolDef, 0, len(a.toolDefs))
	for _, def := range a.toolDefs {
		if def.Name == readOnlyDelegateToolName {
			continue
		}
		tool, ok := a.tools[def.Name]
		if !ok {
			continue
		}
		meta := tools.MetadataFor(tool)
		if !meta.ReadOnly || !meta.ConcurrencySafe {
			continue
		}
		subTools[def.Name] = tool
		subDefs = append(subDefs, def)
	}

	contextManager := contextmgr.New(0)
	if a.contextManager != nil {
		// Copy the existing thresholds so delegated read-only work stays bounded
		// by the same compaction budget, while keeping history isolated.
		copy := *a.contextManager
		contextManager = &copy
	}

	return &Agent{
		rootDir:                   a.rootDir,
		maxSteps:                  clampMaxSteps(a.maxSteps, 4),
		contextManager:            contextManager,
		outputLanguageInstruction: a.outputLanguageInstruction,
		messages:                  a.messages,
		enableStreaming:           false,
		client:                    a.client,
		tools:                     subTools,
		toolDefs:                  subDefs,
	}
}

func shouldShareAdditionWithReadOnlyDelegate(key string) bool {
	key = strings.TrimSpace(strings.ToLower(key))
	switch {
	case key == "skills":
		return true
	case strings.HasPrefix(key, "session:"):
		return true
	default:
		return false
	}
}

func renderReadOnlyDelegateContract(request readOnlyDelegateRequest) string {
	lines := []string{
		"Delegated subtask contract:",
		"- You are a read-only sub-agent. Use only inspection, comparison, and summarization tools.",
		"- Do not request file edits, shell writes, Git writes, or direct user prompts.",
		"- If the task would require a write or user clarification, explain the blocker briefly and stop.",
		"- Return a concise report that the parent agent can act on directly.",
	}
	if request.Deliverable != "" {
		lines = append(lines, "Preferred deliverable: "+request.Deliverable)
	}
	return strings.Join(lines, "\n")
}

func renderReadOnlyDelegateResult(request readOnlyDelegateRequest, result string) string {
	lines := []string{
		"Sub-agent summary:",
		strings.TrimSpace(result),
	}
	if request.Deliverable != "" {
		lines = append(lines, "Requested deliverable: "+request.Deliverable)
	}
	return strings.Join(filterNonEmptyStrings(lines...), "\n")
}

func clampMaxSteps(current int, cap int) int {
	if current <= 0 {
		current = 8
	}
	if cap > 0 && current > cap {
		return cap
	}
	return current
}

func (a *Agent) systemPrompt() string {
	body := fmt.Sprintf(
		"You are Monet, a local coding agent operating inside workspace root %q.\n"+
			"Use tools when necessary. Prefer inspecting files before editing them.\n"+
			"Use apply_patch for code changes and keep each hunk small with enough context to be unique.\n"+
			"For apply_patch, always send valid JSON arguments like {\"patch\":\"...\"}; never send raw patch text.\n"+
			"For apply_patch Add File sections, prefix every file-content line with +, including blank lines.\n"+
			"Only reference paths inside the workspace root. Keep edits minimal and focused.\n"+
			"If a missing requirement or constraint blocks progress and the user should clarify in free text, use ask_user_input instead of guessing or failing.\n"+
			"If the task has multiple high-impact options and the user should decide, use ask_user_choice instead of guessing.\n"+
			"For low-risk exploration or summarization subtasks, prefer delegate_read_only instead of polluting the main conversation with exploratory tool chatter.\n"+
			"When you have enough information, answer the user directly.",
		a.rootDir,
	)
	if a.outputLanguageInstruction != "" {
		body += "\n" + a.outputLanguageInstruction
	}
	return renderPromptSection(promptSection{
		Title: "Stable operating instructions",
		Note:  "This section should change rarely. Keep it stable unless Monet's global behavior changes.",
		Body:  body,
	})
}

func renderTaskBrief(brief *TaskBrief) string {
	if brief == nil {
		return ""
	}
	return strings.TrimSpace(brief.render())
}

func shouldRecordTaskProgress(intent planIntent, result string) bool {
	if intent.planOnly {
		return false
	}
	return strings.TrimSpace(result) != ""
}

func blockedToolCallKey(name string, args json.RawMessage) string {
	return strings.TrimSpace(name) + "\n" + strings.TrimSpace(string(args))
}

func cloneMessages(in []llm.Message) []llm.Message {
	if len(in) == 0 {
		return nil
	}

	out := make([]llm.Message, 0, len(in))
	for _, msg := range in {
		copied := llm.Message{
			Role:       msg.Role,
			Content:    msg.Content,
			ToolCallID: msg.ToolCallID,
		}
		if len(msg.ToolCalls) > 0 {
			copied.ToolCalls = make([]llm.ToolCall, 0, len(msg.ToolCalls))
			for _, call := range msg.ToolCalls {
				copied.ToolCalls = append(copied.ToolCalls, llm.ToolCall{
					ID:        call.ID,
					Name:      call.Name,
					Arguments: append(json.RawMessage(nil), call.Arguments...),
				})
			}
		}
		out = append(out, copied)
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}

	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func promptLayerForSystemAddition(key string) promptLayer {
	key = strings.TrimSpace(strings.ToLower(key))
	switch {
	case strings.HasPrefix(key, "memoized:"), strings.HasPrefix(key, "session:"):
		return promptLayerMemoized
	case strings.HasPrefix(key, "volatile:"), strings.HasPrefix(key, "turn:"):
		return promptLayerVolatile
	}

	switch key {
	case "conversation_summary", "skills":
		return promptLayerMemoized
	default:
		return promptLayerVolatile
	}
}

func renderPromptSection(section promptSection) string {
	body := strings.TrimSpace(section.Body)
	if body == "" {
		return ""
	}

	var parts []string
	if title := strings.TrimSpace(section.Title); title != "" {
		parts = append(parts, "## "+title)
	}
	if note := strings.TrimSpace(section.Note); note != "" {
		parts = append(parts, note)
	}
	parts = append(parts, body)
	return strings.Join(parts, "\n")
}

func filterNonEmptyStrings(parts ...string) []string {
	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			filtered = append(filtered, trimmed)
		}
	}
	return filtered
}

func (s *Session) recordEvent(event Event) {
	if s == nil || s.agent == nil || s.agent.eventSink == nil {
		return
	}
	if event.Time.IsZero() {
		event.Time = time.Now()
	}
	_ = s.agent.eventSink.WriteEvent(event)
}
