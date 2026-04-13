package console

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monet/internal/agent"
	"monet/internal/contextmgr"
	"monet/internal/i18n"
	"monet/internal/llm"
	"monet/internal/sessionstore"
	"monet/internal/skills"
	"monet/internal/workspace"
)

func TestRunInteractiveAllowsQueuedInputWhileWaitingForModel(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &interactiveStubClient{
		delay: 200 * time.Millisecond,
		responses: []llm.Response{
			{Content: "第一轮完成"},
			{Content: "第二轮完成"},
		},
		requestStarted: make(chan int, 4),
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	source := newScriptedReader()
	source.Append("先做第一轮\n")

	buffered := bufio.NewReader(source)
	input := &SharedLineInput{
		reader:          buffered,
		lineInput:       NewBufferedLineInput(buffered),
		file:            openTempTTYLikeFile(t),
		stdinIsTerminal: true,
		lease:           make(chan struct{}, 1),
		ready: func(*os.File) bool {
			return source.Ready()
		},
	}
	input.lease <- struct{}{}

	go func() {
		<-client.requestStarted
		source.Append("补充第二轮约束\n")
		<-client.requestStarted
		source.Close()
	}()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err = RunInteractive(context.Background(), InteractiveOptions{
		Runner:          runner,
		SkillStore:      skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		SessionFile:     "",
		Messages:        messages,
		Theme:           theme,
		Input:           input,
		StdinIsTerminal: true,
		Out:             &stdout,
		ErrOut:          &stderr,
	})
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	rendered := stdout.String()
	for _, want := range []string{
		"monet> 补充第二轮约束",
		messages.TaskInputQueued(),
		messages.TaskContinuingQueuedInput(),
		"第一轮完成",
		"第二轮完成",
	} {
		if !bytes.Contains([]byte(rendered), []byte(want)) {
			t.Fatalf("missing %q in output: %q", want, rendered)
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}

func TestRunInteractiveStatusShowsWaitingModelPhase(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &interactiveStubClient{
		delay: 250 * time.Millisecond,
		responses: []llm.Response{
			{Content: "第一轮完成"},
		},
		requestStarted: make(chan int, 2),
	}
	tracker := NewTaskTracker()
	runner := agent.New(agent.Config{
		RootDir:   ".",
		MaxSteps:  4,
		Client:    client,
		EventSink: tracker,
	})

	source := newScriptedReader()
	source.Append("先做第一轮\n")

	buffered := bufio.NewReader(source)
	input := &SharedLineInput{
		reader:          buffered,
		lineInput:       NewBufferedLineInput(buffered),
		file:            openTempTTYLikeFile(t),
		stdinIsTerminal: true,
		lease:           make(chan struct{}, 1),
		ready: func(*os.File) bool {
			return source.Ready()
		},
	}
	input.lease <- struct{}{}

	go func() {
		<-client.requestStarted
		source.Append("/status\n")
		time.Sleep(350 * time.Millisecond)
		source.Close()
	}()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err = RunInteractive(context.Background(), InteractiveOptions{
		Runner:          runner,
		SkillStore:      skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		SessionFile:     "",
		Messages:        messages,
		Theme:           theme,
		Tracker:         tracker,
		Input:           input,
		StdinIsTerminal: true,
		Out:             &stdout,
		ErrOut:          &stderr,
	})
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if !strings.Contains(stdout.String(), messages.StatusPhaseWaitingModel()) {
		t.Fatalf("missing waiting model phase in %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}

func TestStatusPhaseLineShowsRunningTool(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	got := statusPhaseLine(messages, TaskSnapshot{
		Phase:    "tool",
		ToolName: "apply_patch",
	})
	if got != messages.StatusPhaseTool("apply_patch") {
		t.Fatalf("unexpected tool phase line: %q", got)
	}
}

func TestStatusPhaseLineShowsPlanStep(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	got := statusPhaseLine(messages, TaskSnapshot{Phase: "plan_step"})
	if got != messages.StatusPhasePlanStep() {
		t.Fatalf("unexpected plan step phase line: %q", got)
	}
}

func TestStatusPhaseLineShowsDelegate(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	got := statusPhaseLine(messages, TaskSnapshot{Phase: "delegate"})
	if got != messages.StatusPhaseDelegate() {
		t.Fatalf("unexpected delegate phase line: %q", got)
	}
}

func TestHandleActiveCommandStatusShowsQueuedInputPreview(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	tracker := NewTaskTracker()
	if err := tracker.WriteEvent(agent.Event{Type: "user_turn"}); err != nil {
		t.Fatalf("write event: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{}, messages, tracker)
	state.setDeferredQueuedPrompt("补充第二轮约束")

	var out bytes.Buffer
	handled, shouldExit, err := state.handleActiveCommand("/status", &out, Theme{}, &interactiveTask{})
	if err != nil {
		t.Fatalf("handle active command: %v", err)
	}
	if !handled || shouldExit {
		t.Fatalf("unexpected command result: handled=%v shouldExit=%v", handled, shouldExit)
	}

	want := messages.StatusQueuedInput("补充第二轮约束")
	if !strings.Contains(out.String(), want) {
		t.Fatalf("missing queued input preview %q in %q", want, out.String())
	}
}

func TestHandleCommandPauseWhenIdleReportsNoActiveTask(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{}, messages, nil)

	var out bytes.Buffer
	result, err := state.handleCommand("/pause", &out, Theme{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.handled {
		t.Fatalf("expected /pause to be handled, got %+v", result)
	}
	if !strings.Contains(out.String(), messages.NoActiveTask()) {
		t.Fatalf("missing no active task message in %q", out.String())
	}
}

func TestPrintActiveStatusShowsQueuedInputPreview(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printActiveStatus(&out, messages, Theme{}, nil, nil, TaskSnapshot{
		Active: true,
		Phase:  "model",
	}, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{
		queuedInput: "补充第二轮约束\n并且顺手补测试",
	})

	want := messages.StatusQueuedInput("补充第二轮约束 并且顺手补测试")
	if !strings.Contains(out.String(), want) {
		t.Fatalf("missing queued input preview %q in %q", want, out.String())
	}
}

func TestPrintIdleStatusShowsRecoveryHint(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printIdleStatus(&out, messages, Theme{}, nil, nil, nil, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{
		recoveryBoundary: messages.RecoveryBoundaryPrompt("修复这个错误"),
		recoveryHint:     messages.RecoveryHintRetry(),
	})

	if !strings.Contains(out.String(), messages.RecoveryBoundaryPrompt("修复这个错误")) {
		t.Fatalf("missing recovery boundary in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.RecoveryHintRetry()) {
		t.Fatalf("missing recovery hint in %q", out.String())
	}
}

func TestPrintIdleStatusShowsQueuedInputPreview(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printIdleStatus(&out, messages, Theme{}, nil, nil, nil, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{
		queuedInput: "补充第二轮约束\n并且顺手补测试",
	})

	want := messages.StatusQueuedInput("补充第二轮约束 并且顺手补测试")
	if !strings.Contains(out.String(), want) {
		t.Fatalf("missing queued input preview %q in %q", want, out.String())
	}
}

func TestPrintIdleStatusShowsContextReport(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printIdleStatus(&out, messages, Theme{}, nil, nil, &contextmgr.Report{
		Stage:                  contextmgr.WaterlineCompacting,
		OriginalMessages:       18,
		FinalMessages:          12,
		OriginalEstimatedRunes: 5200,
		FinalEstimatedRunes:    2800,
		SummaryLines:           7,
		TrimmedToolOutputs:     2,
		FoldedToolRounds:       1,
		DeduplicatedFailures:   3,
	}, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{})

	if !strings.Contains(out.String(), messages.StatusContextWaterline("compacting")) {
		t.Fatalf("missing context waterline in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusContextCompaction(18, 12, 5200, 2800, 2, 1, 3, 7)) {
		t.Fatalf("missing context compaction summary in %q", out.String())
	}
}

func TestRunInteractivePausePreservesQueuedInputForContinue(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &interactiveStubClient{
		delay: 300 * time.Millisecond,
		responses: []llm.Response{
			{Content: "恢复后第一轮完成"},
			{Content: "第二轮完成"},
		},
		requestStarted:  make(chan int, 4),
		requestFinished: make(chan int, 4),
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	source := newScriptedReader()
	source.Append("先做第一轮\n")

	buffered := bufio.NewReader(source)
	input := &SharedLineInput{
		reader:          buffered,
		lineInput:       NewBufferedLineInput(buffered),
		file:            openTempTTYLikeFile(t),
		stdinIsTerminal: true,
		lease:           make(chan struct{}, 1),
		ready: func(*os.File) bool {
			return source.Ready()
		},
	}
	input.lease <- struct{}{}

	go func() {
		<-client.requestStarted
		source.Append("补充第二轮约束\n")
		source.Append("/pause\n")
		time.Sleep(200 * time.Millisecond)
		source.Append("/continue\n")
		waitForRequestCount(client.requestFinished, 2)
		waitForRequestCount(client.requestFinished, 3)
		source.Close()
	}()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err = RunInteractive(context.Background(), InteractiveOptions{
		Runner:          runner,
		SkillStore:      skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		SessionFile:     "",
		Messages:        messages,
		Theme:           theme,
		Input:           input,
		StdinIsTerminal: true,
		Out:             &stdout,
		ErrOut:          &stderr,
	})
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	rendered := stdout.String()
	for _, want := range []string{
		messages.TaskPauseRequested(),
		messages.TaskPaused(),
		messages.TaskQueuedInputPreserved(),
		messages.RecoveryHintContinue(),
		messages.TaskContinuingQueuedInput(),
		"恢复后第一轮完成",
		"第二轮完成",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("missing %q in output: %q", want, rendered)
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
}

func TestPrintActiveStatusShowsTaskBrief(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printActiveStatus(&out, messages, Theme{}, &agent.TaskBrief{
		Objective:   "修复长任务恢复问题",
		Constraints: []string{"保留中英文输出"},
		Decisions:   []string{"日志格式选哪个？ => JSONL - 便于排查"},
		Progress:    []string{"1. 保存 runtime checkpoint"},
		NextStep:    "2/3 持久化运行中状态",
	}, nil, TaskSnapshot{
		Active: true,
		Phase:  "model",
	}, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{})

	if !strings.Contains(out.String(), messages.StatusTaskObjective("修复长任务恢复问题")) {
		t.Fatalf("missing task objective in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusTaskConstraint("保留中英文输出")) {
		t.Fatalf("missing constraint in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusTaskDecision("日志格式选哪个？ => JSONL - 便于排查")) {
		t.Fatalf("missing decision in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusTaskProgress("1. 保存 runtime checkpoint")) {
		t.Fatalf("missing progress in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusTaskNextStep("2/3 持久化运行中状态")) {
		t.Fatalf("missing next step in %q", out.String())
	}
}

func TestPrintActiveStatusShowsDelegateTask(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printActiveStatus(&out, messages, Theme{}, nil, nil, TaskSnapshot{
		Active:      true,
		Phase:       "delegate",
		CurrentStep: "检查仓库结构",
	}, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{})

	if !strings.Contains(out.String(), messages.StatusPhaseDelegate()) {
		t.Fatalf("missing delegate phase in %q", out.String())
	}
	if !strings.Contains(out.String(), messages.StatusCurrentDelegate("检查仓库结构")) {
		t.Fatalf("missing delegate task in %q", out.String())
	}
}

func TestPrintActiveStatusShowsRuntimeError(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printActiveStatus(&out, messages, Theme{}, nil, nil, TaskSnapshot{
		Active:    true,
		Phase:     "tool",
		ToolName:  "read_file",
		LastError: "permission denied",
	}, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{})

	if !strings.Contains(out.String(), messages.StatusRuntimeError("permission denied")) {
		t.Fatalf("missing runtime error in %q", out.String())
	}
}

func TestPrintIdleStatusShowsTaskBriefRisk(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	var out bytes.Buffer
	printIdleStatus(&out, messages, Theme{}, &agent.TaskBrief{
		Objective: "修复长任务恢复问题",
		Risks:     []string{"plan step 2/3 (持久化运行中状态): provider timeout"},
	}, nil, nil, llm.Usage{}, workspaceStatusForTest(), nil, statusDisplayHints{})

	if !strings.Contains(out.String(), messages.StatusTaskRisk("plan step 2/3 (持久化运行中状态): provider timeout")) {
		t.Fatalf("missing task risk in %q", out.String())
	}
}

func TestInteractiveStateRecoveryHintPrefersRetryWithoutPlan(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{}, messages, nil)
	state.setRecoverablePrompt("重新生成补丁")

	if got := state.recoveryHintMessage(); got != messages.RecoveryHintRetry() {
		t.Fatalf("unexpected retry hint: %q", got)
	}
	if got := state.recoveryBoundaryMessage(); got != messages.RecoveryBoundaryPrompt("重新生成补丁") {
		t.Fatalf("unexpected retry boundary: %q", got)
	}
}

func TestInteractiveStateRecoveryHintPrefersContinueWithPlan(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{}, messages, nil)
	state.setRecoverablePrompt("继续执行")
	state.setRecoverablePlan(&agent.ExecutionPlan{
		Raw: "1. [>] 修复\n2. [ ] 测试",
		Steps: []agent.ExecutionPlanStep{
			{Title: "修复", Status: "in_progress"},
			{Title: "测试", Status: "pending"},
		},
	})
	state.session.SetPendingPlan(state.recoverablePlan)

	if got := state.recoveryHintMessage(); got != messages.RecoveryHintContinue() {
		t.Fatalf("unexpected continue hint: %q", got)
	}
	if got := state.recoveryBoundaryMessage(); got != messages.RecoveryBoundaryPlan("1/2 修复") {
		t.Fatalf("unexpected continue boundary: %q", got)
	}
}

func TestNewInteractiveStateRestoresRuntimeRecoveryState(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{
		RecoverablePrompt:    "继续修复",
		DeferredQueuedPrompt: "补充约束",
		RecoverablePlan: &agent.ExecutionPlan{
			Raw: "1. [>] 检查\n2. [ ] 修改",
			Steps: []agent.ExecutionPlanStep{
				{Title: "检查", Status: "in_progress"},
				{Title: "修改", Status: "pending"},
			},
		},
		TaskBrief: &agent.TaskBrief{
			Objective:   "修复交互恢复问题",
			Constraints: []string{"保持中英文输出一致"},
		},
		RecoveryPreference: "continue",
	}, messages, nil)

	if state.recoverablePrompt != "继续修复" {
		t.Fatalf("unexpected recoverable prompt: %q", state.recoverablePrompt)
	}
	if state.queuedStatusInput() != "补充约束" {
		t.Fatalf("unexpected queued prompt: %q", state.queuedStatusInput())
	}
	if state.session.PendingPlan() == nil || len(state.session.PendingPlan().Steps) != 2 {
		t.Fatalf("expected recoverable plan to be restored, got %+v", state.session.PendingPlan())
	}
	if state.session.TaskBrief() == nil || state.session.TaskBrief().Objective != "修复交互恢复问题" {
		t.Fatalf("expected recoverable prompt to prime task brief, got %+v", state.session.TaskBrief())
	}
	if len(state.session.TaskBrief().Constraints) != 1 || state.session.TaskBrief().Constraints[0] != "保持中英文输出一致" {
		t.Fatalf("unexpected restored task brief constraints: %+v", state.session.TaskBrief())
	}
	if got := state.recoveryHintMessage(); got != messages.RecoveryHintContinue() {
		t.Fatalf("unexpected restored recovery hint: %q", got)
	}
}

func TestHandlePlanCommandRecordsUserDecision(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   &interactiveStubClient{},
	})
	state := newInteractiveState(runner, skills.NewStore(t.TempDir()), nil, nil, sessionstore.RuntimeState{}, messages, nil)
	state.session.SetPendingPlan(&agent.ExecutionPlan{
		Raw: "1. [ ] 检查\n2. [ ] 修复\n3. [ ] 测试",
		Steps: []agent.ExecutionPlanStep{
			{Title: "检查", Status: "pending"},
			{Title: "修复", Status: "pending"},
			{Title: "测试", Status: "pending"},
		},
	})

	var out bytes.Buffer
	if _, err := state.handlePlanCommand([]string{"/plan", "skip"}, &out, Theme{}); err != nil {
		t.Fatalf("skip plan step: %v", err)
	}
	if _, err := state.handlePlanCommand([]string{"/plan", "move", "2", "1"}, &out, Theme{}); err != nil {
		t.Fatalf("move plan step: %v", err)
	}

	brief := state.session.TaskBrief()
	if brief == nil || len(brief.Decisions) < 2 {
		t.Fatalf("expected recorded decisions, got %+v", brief)
	}
	if brief.Decisions[len(brief.Decisions)-2] != messages.PlanSkipped("检查") {
		t.Fatalf("unexpected skipped decision: %+v", brief.Decisions)
	}
	if brief.Decisions[len(brief.Decisions)-1] != messages.PlanMoved(2, 1) {
		t.Fatalf("unexpected moved decision: %+v", brief.Decisions)
	}
}

type interactiveStubClient struct {
	delay           time.Duration
	responses       []llm.Response
	requestStarted  chan int
	requestFinished chan int
	mu              sync.Mutex
	requests        []llm.Request
}

func (c *interactiveStubClient) Create(ctx context.Context, req llm.Request) (llm.Response, error) {
	return c.create(ctx, req)
}

func (c *interactiveStubClient) create(ctx context.Context, req llm.Request) (llm.Response, error) {
	c.mu.Lock()
	c.requests = append(c.requests, req)
	requestCount := len(c.requests)
	c.mu.Unlock()

	if c.requestStarted != nil {
		c.requestStarted <- requestCount
	}
	if c.delay > 0 {
		timer := time.NewTimer(c.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		}
	}
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	if c.requestFinished != nil {
		c.requestFinished <- requestCount
	}
	return resp, nil
}

type scriptedReader struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	closed bool
	cond   *sync.Cond
}

func newScriptedReader() *scriptedReader {
	reader := &scriptedReader{}
	reader.cond = sync.NewCond(&reader.mu)
	return reader
}

func (r *scriptedReader) Append(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.buf.WriteString(text)
	r.cond.Broadcast()
}

func (r *scriptedReader) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.closed = true
	r.cond.Broadcast()
}

func (r *scriptedReader) Ready() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.buf.Len() > 0
}

func (r *scriptedReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for r.buf.Len() == 0 && !r.closed {
		r.cond.Wait()
	}
	if r.buf.Len() == 0 && r.closed {
		return 0, io.EOF
	}
	return r.buf.Read(p)
}

func workspaceStatusForTest() workspace.GitStatus {
	return workspace.GitStatus{}
}

func waitForRequestCount(ch <-chan int, target int) {
	for {
		if <-ch == target {
			return
		}
	}
}
