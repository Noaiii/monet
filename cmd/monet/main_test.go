package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"monet/internal/agent"
	"monet/internal/config"
	"monet/internal/console"
	"monet/internal/i18n"
	"monet/internal/llm"
	"monet/internal/sessionstore"
	"monet/internal/skills"
)

func TestResolveInvocationFromFlag(t *testing.T) {
	file := openTempFile(t, "unused")

	got, err := resolveInvocation(" fix the tests ", nil, file, false)
	if err != nil {
		t.Fatalf("resolve invocation: %v", err)
	}
	if got.Mode != modeOneShot || got.Prompt != "fix the tests" {
		t.Fatalf("unexpected invocation: %+v", got)
	}
}

func TestResolveInvocationFromArgs(t *testing.T) {
	file := openTempFile(t, "unused")

	got, err := resolveInvocation("", []string{"fix", "the", "tests"}, file, false)
	if err != nil {
		t.Fatalf("resolve invocation: %v", err)
	}
	if got.Mode != modeOneShot || got.Prompt != "fix the tests" {
		t.Fatalf("unexpected invocation: %+v", got)
	}
}

func TestResolveInvocationFromStdin(t *testing.T) {
	file := openTempFile(t, "summarize repo\n")

	got, err := resolveInvocation("", nil, file, false)
	if err != nil {
		t.Fatalf("resolve invocation: %v", err)
	}
	if got.Mode != modeOneShot || got.Prompt != "summarize repo" {
		t.Fatalf("unexpected invocation: %+v", got)
	}
}

func TestResolveInvocationInteractive(t *testing.T) {
	got, err := resolveInvocation("", nil, bytes.NewBuffer(nil), true)
	if err != nil {
		t.Fatalf("resolve invocation: %v", err)
	}
	if got.Mode != modeInteractive {
		t.Fatalf("unexpected invocation: %+v", got)
	}
}

func TestResolveInvocationMissing(t *testing.T) {
	file := openTempFile(t, "   ")

	_, err := resolveInvocation("", nil, file, false)
	if err == nil {
		t.Fatal("expected missing prompt error")
	}
}

func TestMaybePrintConfigExample(t *testing.T) {
	var stdout bytes.Buffer

	handled, err := maybePrintConfigExample(&stdout, true)
	if err != nil {
		t.Fatalf("print config example: %v", err)
	}
	if !handled {
		t.Fatal("expected example branch to be handled")
	}
	out := stdout.String()
	if !strings.Contains(out, `"default_profile"`) {
		t.Fatalf("expected default_profile in example output, got %q", out)
	}
	if !strings.Contains(out, `"profiles"`) {
		t.Fatalf("expected profiles in example output, got %q", out)
	}
}

func TestBuildConfigReportIncludesProfileAndSetupHints(t *testing.T) {
	report := buildConfigReport(
		"/tmp/workspace",
		config.Settings{
			BaseURL:            "https://example.test/v1",
			Model:              "test-model",
			Language:           "zh",
			ColorMode:          "auto",
			Theme:              "default",
			SkillsDir:          "skills",
			SessionFile:        ".monet/session.json",
			RequestTimeoutSec:  300,
			MaxHistoryMessages: 12,
			MaxSteps:           8,
			APIKeyEnv:          "ARK_CODE_API_KEY",
		},
		config.Metadata{
			AvailableProfiles:     []string{"ark", "openai"},
			SelectedProfile:       "ark",
			SelectedProfileSource: "flag -profile",
			TrustIssues: []config.TrustIssue{
				{Path: "/tmp/workspace/.monet.json", Field: "allow_shell", Reason: "workspace config cannot set high-risk fields"},
			},
		},
		map[string]bool{},
		"",
	)

	if report.SelectedProfile != "ark" {
		t.Fatalf("expected selected profile ark, got %q", report.SelectedProfile)
	}
	if strings.Join(report.AvailableProfiles, ",") != "ark,openai" {
		t.Fatalf("unexpected available profiles: %v", report.AvailableProfiles)
	}
	if report.APIKey.ExpectedEnv != "ARK_CODE_API_KEY" {
		t.Fatalf("expected ARK_CODE_API_KEY, got %+v", report.APIKey)
	}
	if len(report.Issues) == 0 {
		t.Fatalf("expected issues in config report, got %+v", report)
	}
	var hasConfigIssue bool
	var hasAPIKeyIssue bool
	var hasTrustIssue bool
	for _, issue := range report.Issues {
		switch issue.Code {
		case "no_config_files_loaded":
			hasConfigIssue = true
		case "api_key_missing":
			hasAPIKeyIssue = true
		case "workspace_config_field_ignored":
			hasTrustIssue = true
		}
	}
	if !hasConfigIssue || !hasAPIKeyIssue || !hasTrustIssue {
		t.Fatalf("expected config and api key issues, got %+v", report.Issues)
	}
	commands := strings.Join(report.SuggestedCommands, "\n")
	if !strings.Contains(commands, "export ARK_CODE_API_KEY=...") {
		t.Fatalf("expected api key export hint, got %q", commands)
	}
	if !strings.Contains(commands, `monet -print-config-example > "/tmp/workspace/.monet.local.json"`) {
		t.Fatalf("expected config example hint, got %q", commands)
	}
}

func TestMaybePrintConfigReportOutputsValidJSON(t *testing.T) {
	var stdout bytes.Buffer
	report := buildConfigReport(
		"/tmp/workspace",
		config.Settings{
			BaseURL:            "https://example.test/v1",
			Model:              "test-model",
			Language:           "zh",
			ColorMode:          "auto",
			Theme:              "default",
			SkillsDir:          "skills",
			SessionFile:        ".monet/session.json",
			RequestTimeoutSec:  300,
			MaxHistoryMessages: 12,
			MaxSteps:           8,
			APIKey:             "secret",
		},
		config.Metadata{
			LoadedPaths:           []string{"/tmp/workspace/.monet.json"},
			SelectedProfile:       "ark",
			SelectedProfileSource: "config field default_profile",
		},
		map[string]bool{"api-key": true},
		"secret",
	)

	handled, err := maybePrintConfigReport(&stdout, true, report)
	if err != nil {
		t.Fatalf("print config report: %v", err)
	}
	if !handled {
		t.Fatal("expected report branch to be handled")
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("expected valid json report, got err=%v output=%q", err, stdout.String())
	}
	if got := decoded["selected_profile"]; got != "ark" {
		t.Fatalf("expected selected_profile ark, got %#v", got)
	}
	apiKey, ok := decoded["api_key"].(map[string]any)
	if !ok {
		t.Fatalf("expected api_key object, got %#v", decoded["api_key"])
	}
	if got := apiKey["source"]; got != "flag" {
		t.Fatalf("expected api key source flag, got %#v", got)
	}
}

func TestMaybeAddConfigInspectionHint(t *testing.T) {
	err := maybeAddConfigInspectionHint(errors.New("API key is not set; set OPENAI_API_KEY or pass -api-key"))
	if err == nil {
		t.Fatal("expected wrapped error")
	}
	if !strings.Contains(err.Error(), "monet -show-config") {
		t.Fatalf("expected show-config hint, got %q", err.Error())
	}
}

func TestMaybeAddConfigInspectionHintLeavesUnrelatedErrorsUntouched(t *testing.T) {
	err := errors.New("network timeout")
	if got := maybeAddConfigInspectionHint(err); got != err {
		t.Fatalf("expected unrelated error to pass through, got %q", got.Error())
	}
}

func TestSummarizeTrustIssues(t *testing.T) {
	got := summarizeTrustIssues([]config.TrustIssue{
		{Path: "/tmp/workspace/.monet.json", Field: "allow_shell"},
		{Path: "/tmp/workspace/.monet.json", Field: "auto_approve"},
	})
	if len(got) != 1 {
		t.Fatalf("expected one summary line, got %v", got)
	}
	if !strings.Contains(got[0], "allow_shell, auto_approve") {
		t.Fatalf("unexpected summary line: %q", got[0])
	}
}

func TestRunInteractiveClearAndExit(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		responses: []llm.Response{
			{
				Content: "第一轮回复",
				Usage:   llm.Usage{InputTokens: 10, OutputTokens: 2, TotalTokens: 12},
			},
			{
				Content: "第二轮回复",
				Usage:   llm.Usage{InputTokens: 8, OutputTokens: 3, TotalTokens: 11},
			},
		},
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"第一句",
		"/clear",
		"第二句",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}

	out := stdout.String()
	if !bytes.Contains([]byte(out), []byte("Monet 交互模式")) {
		t.Fatalf("missing banner: %s", out)
	}
	if !bytes.Contains([]byte(out), []byte("第一轮回复")) {
		t.Fatalf("missing first response: %s", out)
	}
	if !bytes.Contains([]byte(out), []byte("会话已清空。")) {
		t.Fatalf("missing clear message: %s", out)
	}
	if !bytes.Contains([]byte(out), []byte("第二轮回复")) {
		t.Fatalf("missing second response: %s", out)
	}
	if !bytes.Contains([]byte(out), []byte("Token 用量")) {
		t.Fatalf("missing usage summary: %s", out)
	}

	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	if len(client.requests[1].Messages) != 1 || client.requests[1].Messages[0].Content != "第二句" {
		t.Fatalf("expected cleared session, got messages: %+v", client.requests[1].Messages)
	}
}

func TestRunInteractiveSkillUseInjectsSystemPrompt(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	skillsRoot := t.TempDir()
	mustWriteSkillFile(t, skillsRoot, "backend-review", "# Backend Review\n\nReview backend changes carefully.")

	client := &stubClient{
		responses: []llm.Response{
			{Content: "收到"},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"/skill use backend-review",
		"请帮我评审后端改动",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(skillsRoot),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if len(client.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}

	systemPrompt := client.requests[0].SystemPrompt
	if !strings.Contains(systemPrompt, "Skill: backend-review") {
		t.Fatalf("missing skill marker: %s", systemPrompt)
	}
	if !strings.Contains(systemPrompt, "Review backend changes carefully.") {
		t.Fatalf("missing skill body: %s", systemPrompt)
	}
}

func TestRunInteractiveShowsWaitingNoticeForSlowResponse(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		delay: 350 * time.Millisecond,
		responses: []llm.Response{
			{Content: "收到"},
		},
	}

	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"慢一点",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), messages.WaitingForResponse()) {
		t.Fatalf("missing waiting notice: %s", stdout.String())
	}
}

func TestRunInteractivePlanCommands(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码\n3. 运行测试"},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})
	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("build pending plan: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"/status",
		"/plan show",
		"/plan skip",
		"/plan move 3 2",
		"/plan clear",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		session,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	rendered := stdout.String()
	for _, want := range []string{
		"当前状态",
		"当前没有运行中的任务。",
		"执行计划",
		"已跳过下一步: 检查仓库",
		"已将步骤 3 移动到位置 2。",
		"已清空当前计划。",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestRunInteractivePlanRunExecutesPendingPlan(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码"},
			{Content: "已完成检查"},
			{Content: "已完成修改"},
			{Content: "修复完成"},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})
	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("build pending plan: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"/plan run",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		session,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if !strings.Contains(stdout.String(), "修复完成") {
		t.Fatalf("missing plan execution result: %q", stdout.String())
	}
}

func TestRunInteractiveStatusShowsSessionUsage(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		responses: []llm.Response{
			{
				Content: "第一轮回复",
				Usage:   llm.Usage{InputTokens: 21, OutputTokens: 8, TotalTokens: 29},
			},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"先来一轮",
		"/status",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if !strings.Contains(stdout.String(), "会话累计 Token: 输入 21 / 输出 8 / 总计 29") {
		t.Fatalf("missing status usage summary: %q", stdout.String())
	}
}

func TestRunInteractiveStatusShowsGitWorkspaceSummary(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	root := t.TempDir()
	runGitCommand(t, root, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatalf("write tracked file: %v", err)
	}
	runGitCommand(t, root, "add", "tracked.txt")
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatalf("update tracked file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write untracked file: %v", err)
	}

	runner := agent.New(agent.Config{
		RootDir:  root,
		MaxSteps: 4,
		Client:   &stubClient{},
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"/status",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	rendered := stdout.String()
	for _, want := range []string{
		"当前分支: main",
		"工作区状态: 已暂存 1 / 已修改 1 / 未跟踪 1",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("missing %q in %q", want, rendered)
		}
	}
}

func TestRunInteractiveRetryReplaysLastFailedPrompt(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		errs: []error{
			errors.New("send request: lookup provider.example: no such host"),
		},
		responses: []llm.Response{
			{Content: "重试成功"},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"修复这个错误",
		"/retry",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		nil,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if len(client.requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(client.requests))
	}
	for i, req := range client.requests {
		if len(req.Messages) != 1 || req.Messages[0].Content != "修复这个错误" {
			t.Fatalf("unexpected request %d messages: %+v", i, req.Messages)
		}
	}
	if !strings.Contains(stdout.String(), "重试成功") {
		t.Fatalf("missing retry success output: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), messages.RecoveryHintRetry()) {
		t.Fatalf("missing recovery hint: %q", stderr.String())
	}
}

func TestRunInteractiveContinueRunsPendingPlan(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}
	theme, err := console.NewTheme("never", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}

	client := &stubClient{
		responses: []llm.Response{
			{Content: "1. 检查仓库\n2. 修改代码"},
			{Content: "已完成检查"},
			{Content: "已完成修改"},
			{Content: "继续执行完成"},
		},
	}
	runner := agent.New(agent.Config{
		RootDir:  ".",
		MaxSteps: 4,
		Client:   client,
	})
	session := runner.NewSession()
	if _, err := session.RunTurn(context.Background(), "先给我计划，再修复测试失败"); err != nil {
		t.Fatalf("build pending plan: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	input := bytes.NewBufferString(stringsJoin(
		"/continue",
		"/exit",
	))

	err = runInteractive(
		context.Background(),
		runner,
		skills.NewStore(filepath.Join(t.TempDir(), "skills")),
		nil,
		session,
		sessionstore.RuntimeState{},
		"",
		messages,
		theme,
		nil,
		nil,
		console.NewSharedLineInput(bufio.NewReader(input), nil, false),
		false,
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run interactive: %v", err)
	}

	if !strings.Contains(stdout.String(), "继续执行完成") {
		t.Fatalf("missing continue execution result: %q", stdout.String())
	}
}

func TestLoadNamedSkillsDeduplicates(t *testing.T) {
	root := t.TempDir()
	mustWriteSkillFile(t, root, "backend-review", "# Backend Review\n\nReview backend changes carefully.")

	got, err := loadNamedSkills(skills.NewStore(root), []string{"backend-review", "backend-review"})
	if err != nil {
		t.Fatalf("load named skills: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("unexpected skill count: %d", len(got))
	}
}

type stubClient struct {
	delay     time.Duration
	errs      []error
	responses []llm.Response
	requests  []llm.Request
}

func (c *stubClient) Create(_ context.Context, req llm.Request) (llm.Response, error) {
	c.requests = append(c.requests, req)
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	if len(c.errs) > 0 {
		err := c.errs[0]
		c.errs = c.errs[1:]
		if err != nil {
			return llm.Response{}, err
		}
	}
	if len(c.responses) == 0 {
		return llm.Response{}, nil
	}

	resp := c.responses[0]
	c.responses = c.responses[1:]
	return resp, nil
}

func stringsJoin(lines ...string) string {
	return stringsWithNewline(lines...)
}

func stringsWithNewline(lines ...string) string {
	if len(lines) == 0 {
		return ""
	}
	return stringsJoinRaw(lines) + "\n"
}

func stringsJoinRaw(lines []string) string {
	var buf bytes.Buffer
	for i, line := range lines {
		if i > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(line)
	}
	return buf.String()
}

func openTempFile(t *testing.T, content string) *os.File {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open temp file: %v", err)
	}
	t.Cleanup(func() {
		file.Close()
	})
	return file
}

func mustWriteSkillFile(t *testing.T, root, name, content string) {
	t.Helper()

	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir skill dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write skill file: %v", err)
	}
}

func runGitCommand(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(output))
	}
}
