package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"monet/internal/agent"
	"monet/internal/config"
	"monet/internal/console"
	"monet/internal/i18n"
	openai "monet/internal/llm/openai"
	"monet/internal/policy"
	"monet/internal/sessionstore"
	"monet/internal/skills"
	"monet/internal/tasklog"
	"monet/internal/tools"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		root               = flag.String("root", ".", "workspace root")
		configFile         = flag.String("config", "", "optional config file path; defaults to ~/.config/monet/config.json and <root>/.monet.json when present")
		profileName        = flag.String("profile", "", "named config profile; overrides default_profile and MONET_PROFILE")
		printConfigExample = flag.Bool("print-config-example", false, "print an example config JSON and exit")
		showConfig         = flag.Bool("show-config", false, "print the active config diagnosis and exit")
		skillsDir          = flag.String("skills-dir", "", "skills directory, relative to the workspace root unless absolute")
		sessionFile        = flag.String("session-file", "", "path to save session state for later resume; defaults to .monet/session.json when unset")
		logFile            = flag.String("log-file", "", "optional JSONL task log file")
		resume             = flag.Bool("resume", false, "resume from the existing session file")
		language           = flag.String("lang", "", "output language: zh or en")
		colorMode          = flag.String("color", "", "color mode: auto, always, never")
		themeName          = flag.String("theme", "", "interactive color theme: default, ocean, sunset")
		prompt             = flag.String("prompt", "", "task prompt")
		model              = flag.String("model", "", "model name")
		baseURL            = flag.String("base-url", "", "OpenAI-compatible API base URL")
		apiKey             = flag.String("api-key", "", "API key (or use OPENAI_API_KEY)")
		autoApprove        = flag.Bool("auto-approve", false, "automatically approve edit and shell actions")
		allowShell         = flag.Bool("allow-shell", false, "allow the agent to run shell commands")
		reqTimeout         = flag.Int("request-timeout-sec", 0, "HTTP request timeout in seconds for provider calls")
		maxHistory         = flag.Int("max-history-messages", 0, "maximum recent messages to keep before compacting older history")
		maxSteps           = flag.Int("max-steps", 0, "maximum tool-call rounds")
	)
	var skillFlags stringListFlag
	flag.Var(&skillFlags, "skill", "activate a skill by name; can be repeated or comma-separated")
	flag.Parse()
	if handled, err := maybePrintConfigExample(os.Stdout, *printConfigExample); handled || err != nil {
		return err
	}

	workspaceRoot, err := filepath.Abs(*root)
	if err != nil {
		return fmt.Errorf("resolve root: %w", err)
	}
	visited := visitedFlags()
	// Config files and env vars establish defaults for repeated local usage; the
	// explicit flags visited below still win so one-off invocations stay
	// predictable.
	settings, metadata, err := config.ResolveWithMetadata(
		workspaceRoot,
		resolveOptionalPath(workspaceRoot, *configFile),
		chooseStringFlag(visited, "profile", *profileName, ""),
	)
	if err != nil {
		return err
	}
	if !*showConfig {
		printConfigTrustWarnings(os.Stderr, metadata)
	}
	settings.APIKey = chooseStringFlag(visited, "api-key", *apiKey, settings.APIKey)
	settings.BaseURL = chooseStringFlag(visited, "base-url", *baseURL, settings.BaseURL)
	settings.Model = chooseStringFlag(visited, "model", *model, settings.Model)
	settings.Language = chooseStringFlag(visited, "lang", *language, settings.Language)
	settings.ColorMode = chooseStringFlag(visited, "color", *colorMode, settings.ColorMode)
	settings.Theme = chooseStringFlag(visited, "theme", *themeName, settings.Theme)
	settings.SkillsDir = chooseStringFlag(visited, "skills-dir", *skillsDir, settings.SkillsDir)
	settings.SessionFile = chooseStringFlag(visited, "session-file", *sessionFile, settings.SessionFile)
	settings.LogFile = chooseStringFlag(visited, "log-file", *logFile, settings.LogFile)
	settings.RequestTimeoutSec = chooseIntFlag(visited, "request-timeout-sec", *reqTimeout, settings.RequestTimeoutSec)
	settings.MaxHistoryMessages = chooseIntFlag(visited, "max-history-messages", *maxHistory, settings.MaxHistoryMessages)
	settings.MaxSteps = chooseIntFlag(visited, "max-steps", *maxSteps, settings.MaxSteps)
	settings.AutoApprove = chooseBoolFlag(visited, "auto-approve", *autoApprove, settings.AutoApprove)
	settings.AllowShell = chooseBoolFlag(visited, "allow-shell", *allowShell, settings.AllowShell)
	if handled, err := maybePrintConfigReport(
		os.Stdout,
		*showConfig,
		buildConfigReport(workspaceRoot, settings, metadata, visited, *apiKey),
	); handled || err != nil {
		return err
	}
	if err := validateRuntimeSettings(settings); err != nil {
		return maybeAddConfigInspectionHint(err)
	}
	invocation, err := resolveInvocation(*prompt, flag.Args(), os.Stdin, isTerminal(os.Stdin))
	if err != nil {
		flag.Usage()
		return err
	}

	skillRoot := resolveSkillsRoot(workspaceRoot, settings.SkillsDir)
	sessionPath := sessionstore.ResolvePath(workspaceRoot, settings.SessionFile)
	logPath := resolveOptionalPath(workspaceRoot, settings.LogFile)
	stdinReader := bufio.NewReader(os.Stdin)
	stdinIsTerminal := isTerminal(os.Stdin)
	stdoutIsTerminal := isTerminal(os.Stdout)
	messages, err := i18n.New(settings.Language)
	if err != nil {
		return maybeAddConfigInspectionHint(err)
	}
	theme, err := console.NewTheme(settings.ColorMode, settings.Theme, stdoutIsTerminal)
	if err != nil {
		return maybeAddConfigInspectionHint(err)
	}

	var logger *tasklog.Logger
	if logPath != "" {
		logger, err = tasklog.Open(logPath)
		if err != nil {
			return err
		}
		defer logger.Close()
	}

	client := openai.NewClient(settings.BaseURL, settings.APIKey, settings.Model, time.Duration(settings.RequestTimeoutSec)*time.Second)
	client.SetAPIKeyEnv(settings.APIKeyEnv)
	sharedInput := console.NewSharedLineInput(stdinReader, os.Stdin, stdinIsTerminal)
	userPrompter := console.NewUserPrompter(sharedInput, os.Stdout, stdinIsTerminal, messages, theme)
	agentTools := tools.Default(tools.Options{
		RootDir:      workspaceRoot,
		SkillsDir:    skillRoot,
		AllowShell:   settings.AllowShell,
		UserPrompter: userPrompter,
	})
	var reporter *console.EventReporter
	var tracker *console.TaskTracker
	if invocation.Mode == modeInteractive && stdinIsTerminal {
		reporter = console.NewEventReporter(os.Stdout, messages, theme)
		reporter.SetAnimator(console.NewStatusAnimator(os.Stdout, theme))
		tracker = console.NewTaskTracker()
		userPrompter.SetPromptHooks(reporter.SuspendStatusLine, reporter.ResumeStatusLine)
	}
	eventSink := agent.NewMultiEventSink(
		logger,
		tracker,
		reporter,
	)
	runner := agent.New(agent.Config{
		RootDir:                   workspaceRoot,
		MaxSteps:                  settings.MaxSteps,
		MaxHistoryMessages:        settings.MaxHistoryMessages,
		OutputLanguageInstruction: messages.AssistantLanguageInstruction(),
		Messages:                  messages,
		EnableStreaming:           reporter != nil && stdoutIsTerminal,
		Client:                    client,
		Tools:                     agentTools,
		EventSink:                 eventSink,
		ApproverFactory: func() policy.Approver {
			approver := policy.NewCLIApprover(sharedInput, os.Stdout, stdinIsTerminal, settings.AutoApprove, messages)
			if reporter != nil {
				approver.SetPromptHooks(reporter.SuspendStatusLine, reporter.ResumeStatusLine)
			}
			return approver
		},
	})
	skillStore := skills.NewStore(skillRoot)
	explicitSkills, err := loadNamedSkills(skillStore, skillFlags)
	if err != nil {
		return err
	}
	initialSession, loadedSkills, initialRuntime, err := sessionstore.PrepareInitialSession(runner, skillStore, explicitSkills, sessionPath, *resume)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch invocation.Mode {
	case modeInteractive:
		return maybeAddConfigInspectionHint(runInteractive(ctx, runner, skillStore, loadedSkills, initialSession, initialRuntime, sessionPath, messages, theme, reporter, tracker, sharedInput, stdinIsTerminal, os.Stdout, os.Stderr))
	case modeOneShot:
		session := initialSession
		if session == nil {
			session = runner.NewSession()
		}
		applySkillsToSession(session, loadedSkills)
		result, err := session.RunTurn(ctx, invocation.Prompt)
		if err != nil {
			return maybeAddConfigInspectionHint(err)
		}
		if err := sessionstore.Save(sessionPath, sessionstore.StateFromSession(session, loadedSkills, sessionstore.RuntimeState{})); err != nil {
			return err
		}
		fmt.Println(result)
		return nil
	default:
		return fmt.Errorf("unknown invocation mode")
	}
}

type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			*f = append(*f, trimmed)
		}
	}
	return nil
}

type invocationMode int

const (
	modeOneShot invocationMode = iota + 1
	modeInteractive
)

type invocation struct {
	Mode   invocationMode
	Prompt string
}

type configReport struct {
	WorkspaceRoot         string              `json:"workspace_root"`
	LoadedConfigFiles     []string            `json:"loaded_config_files"`
	AvailableProfiles     []string            `json:"available_profiles,omitempty"`
	SelectedProfile       string              `json:"selected_profile,omitempty"`
	SelectedProfileSource string              `json:"selected_profile_source,omitempty"`
	EffectiveSettings     configReportValues  `json:"effective_settings"`
	APIKey                configReportAPIKey  `json:"api_key"`
	Issues                []configReportIssue `json:"issues,omitempty"`
	SuggestedCommands     []string            `json:"suggested_commands,omitempty"`
}

type configReportValues struct {
	BaseURL            string `json:"base_url"`
	Model              string `json:"model"`
	Language           string `json:"language"`
	ColorMode          string `json:"color"`
	Theme              string `json:"theme"`
	SkillsDir          string `json:"skills_dir"`
	SessionFile        string `json:"session_file"`
	LogFile            string `json:"log_file,omitempty"`
	RequestTimeoutSec  int    `json:"request_timeout_sec"`
	MaxHistoryMessages int    `json:"max_history_messages"`
	MaxSteps           int    `json:"max_steps"`
	AllowShell         bool   `json:"allow_shell"`
	AutoApprove        bool   `json:"auto_approve"`
}

type configReportAPIKey struct {
	Present     bool   `json:"present"`
	Source      string `json:"source,omitempty"`
	ExpectedEnv string `json:"expected_env"`
	FallbackEnv string `json:"fallback_env,omitempty"`
}

type configReportIssue struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	Field       string `json:"field,omitempty"`
	ConfigPath  string `json:"config_path,omitempty"`
	ExpectedEnv string `json:"expected_env,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

const defaultCLIAPIKeyEnv = "OPENAI_API_KEY"

func resolveInvocation(flagPrompt string, args []string, in io.Reader, stdinIsTerminal bool) (invocation, error) {
	if prompt := strings.TrimSpace(flagPrompt); prompt != "" {
		return invocation{Mode: modeOneShot, Prompt: prompt}, nil
	}

	if prompt := strings.TrimSpace(strings.Join(args, " ")); prompt != "" {
		return invocation{Mode: modeOneShot, Prompt: prompt}, nil
	}

	if stdinIsTerminal {
		return invocation{Mode: modeInteractive}, nil
	}

	content, err := io.ReadAll(in)
	if err != nil {
		return invocation{}, fmt.Errorf("read prompt from stdin: %w", err)
	}

	if prompt := strings.TrimSpace(string(content)); prompt != "" {
		return invocation{Mode: modeOneShot, Prompt: prompt}, nil
	}
	return invocation{}, fmt.Errorf("missing prompt")
}

func runInteractive(ctx context.Context, runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, initialRuntime sessionstore.RuntimeState, sessionFile string, messages i18n.Messages, theme console.Theme, reporter *console.EventReporter, tracker *console.TaskTracker, input *console.SharedLineInput, stdinIsTerminal bool, out io.Writer, errOut io.Writer) error {
	return console.RunInteractive(ctx, console.InteractiveOptions{
		Runner:          runner,
		SkillStore:      skillStore,
		InitialSkills:   initialSkills,
		InitialSession:  initialSession,
		InitialRuntime:  initialRuntime,
		SessionFile:     sessionFile,
		Messages:        messages,
		Theme:           theme,
		Reporter:        reporter,
		Tracker:         tracker,
		Input:           input,
		StdinIsTerminal: stdinIsTerminal,
		Out:             out,
		ErrOut:          errOut,
	})
}

func resolveSkillsRoot(workspaceRoot, configured string) string {
	if filepath.IsAbs(configured) {
		return configured
	}
	return filepath.Join(workspaceRoot, configured)
}

func resolveOptionalPath(workspaceRoot, configured string) string {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return ""
	}
	if filepath.IsAbs(configured) {
		return configured
	}
	return filepath.Join(workspaceRoot, configured)
}

func visitedFlags() map[string]bool {
	set := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		set[f.Name] = true
	})
	return set
}

func chooseStringFlag(visited map[string]bool, name, value, fallback string) string {
	if visited[name] {
		return value
	}
	return fallback
}

func chooseIntFlag(visited map[string]bool, name string, value, fallback int) int {
	if visited[name] {
		return value
	}
	return fallback
}

func chooseBoolFlag(visited map[string]bool, name string, value, fallback bool) bool {
	if visited[name] {
		return value
	}
	return fallback
}

func validateRuntimeSettings(settings config.Settings) error {
	switch {
	case settings.RequestTimeoutSec <= 0:
		return fmt.Errorf("request timeout must be greater than zero")
	case settings.MaxHistoryMessages <= 0:
		return fmt.Errorf("max history messages must be greater than zero")
	case settings.MaxSteps <= 0:
		return fmt.Errorf("max steps must be greater than zero")
	default:
		return nil
	}
}

func maybePrintConfigExample(out io.Writer, enabled bool) (bool, error) {
	if !enabled {
		return false, nil
	}
	example, err := config.ExampleFile()
	if err != nil {
		return true, err
	}
	_, err = fmt.Fprintln(out, example)
	return true, err
}

func maybePrintConfigReport(out io.Writer, enabled bool, report configReport) (bool, error) {
	if !enabled {
		return false, nil
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return true, fmt.Errorf("marshal config report: %w", err)
	}
	_, err = fmt.Fprintln(out, string(data))
	return true, err
}

func buildConfigReport(workspaceRoot string, settings config.Settings, metadata config.Metadata, visited map[string]bool, apiKeyFlag string) configReport {
	report := configReport{
		WorkspaceRoot:         workspaceRoot,
		LoadedConfigFiles:     append([]string(nil), metadata.LoadedPaths...),
		AvailableProfiles:     append([]string(nil), metadata.AvailableProfiles...),
		SelectedProfile:       metadata.SelectedProfile,
		SelectedProfileSource: metadata.SelectedProfileSource,
		EffectiveSettings: configReportValues{
			BaseURL:            settings.BaseURL,
			Model:              settings.Model,
			Language:           settings.Language,
			ColorMode:          settings.ColorMode,
			Theme:              settings.Theme,
			SkillsDir:          settings.SkillsDir,
			SessionFile:        settings.SessionFile,
			LogFile:            settings.LogFile,
			RequestTimeoutSec:  settings.RequestTimeoutSec,
			MaxHistoryMessages: settings.MaxHistoryMessages,
			MaxSteps:           settings.MaxSteps,
			AllowShell:         settings.AllowShell,
			AutoApprove:        settings.AutoApprove,
		},
		APIKey: inspectAPIKey(settings, visited, apiKeyFlag),
	}
	report.Issues, report.SuggestedCommands = collectConfigReportIssues(workspaceRoot, settings, metadata, report.APIKey)
	return report
}

func inspectAPIKey(settings config.Settings, visited map[string]bool, apiKeyFlag string) configReportAPIKey {
	expectedEnv := strings.TrimSpace(settings.APIKeyEnv)
	if expectedEnv == "" {
		expectedEnv = defaultCLIAPIKeyEnv
	}

	report := configReportAPIKey{
		Present:     strings.TrimSpace(settings.APIKey) != "",
		ExpectedEnv: expectedEnv,
	}
	if expectedEnv != defaultCLIAPIKeyEnv {
		report.FallbackEnv = defaultCLIAPIKeyEnv
	}

	switch {
	case visited["api-key"] && strings.TrimSpace(apiKeyFlag) != "":
		report.Source = "flag"
	case strings.TrimSpace(os.Getenv(defaultCLIAPIKeyEnv)) != "":
		report.Source = defaultCLIAPIKeyEnv
	case expectedEnv != defaultCLIAPIKeyEnv && strings.TrimSpace(os.Getenv(expectedEnv)) != "":
		report.Source = expectedEnv
	case report.Present:
		report.Source = "resolved"
	}

	return report
}

func collectConfigReportIssues(workspaceRoot string, settings config.Settings, metadata config.Metadata, apiKey configReportAPIKey) ([]configReportIssue, []string) {
	var issues []configReportIssue
	var commands []string

	if len(metadata.LoadedPaths) == 0 {
		issues = append(issues, configReportIssue{
			Code:     "no_config_files_loaded",
			Severity: "info",
		})
		if workspaceRoot != "" {
			commands = append(commands, fmt.Sprintf("monet -print-config-example > %q", filepath.Join(workspaceRoot, ".monet.local.json")))
		}
	}
	for _, issue := range metadata.TrustIssues {
		issues = append(issues, configReportIssue{
			Code:       "workspace_config_field_ignored",
			Severity:   "warning",
			Field:      issue.Field,
			ConfigPath: issue.Path,
			Detail:     issue.Reason,
		})
	}
	if strings.TrimSpace(settings.BaseURL) == "" {
		issues = append(issues, configReportIssue{
			Code:     "base_url_missing",
			Severity: "error",
			Field:    "base_url",
		})
	}
	if strings.TrimSpace(settings.Model) == "" {
		issues = append(issues, configReportIssue{
			Code:     "model_missing",
			Severity: "error",
			Field:    "model",
		})
	}
	if _, err := i18n.New(settings.Language); err != nil {
		issues = append(issues, configReportIssue{
			Code:     "language_invalid",
			Severity: "error",
			Field:    "language",
			Detail:   err.Error(),
		})
	}
	if _, err := console.NewTheme(settings.ColorMode, settings.Theme, false); err != nil {
		issues = append(issues, configReportIssue{
			Code:     "console_style_invalid",
			Severity: "error",
			Field:    "color/theme",
			Detail:   err.Error(),
		})
	}
	for _, issue := range runtimeSettingIssues(settings) {
		issues = append(issues, issue)
	}
	if !apiKey.Present {
		issues = append(issues, configReportIssue{
			Code:        "api_key_missing",
			Severity:    "error",
			Field:       "api_key",
			ExpectedEnv: apiKey.ExpectedEnv,
		})
		commands = append(commands, fmt.Sprintf("export %s=...", apiKey.ExpectedEnv))
		if apiKey.FallbackEnv != "" {
			commands = append(commands, fmt.Sprintf("export %s=...", apiKey.FallbackEnv))
		}
	}
	if workspaceRoot != "" && len(metadata.TrustIssues) > 0 {
		commands = append(commands, fmt.Sprintf("monet -print-config-example > %q", filepath.Join(workspaceRoot, ".monet.local.json")))
	}
	return issues, uniqueStrings(commands)
}

func runtimeSettingIssues(settings config.Settings) []configReportIssue {
	var issues []configReportIssue
	if settings.RequestTimeoutSec <= 0 {
		issues = append(issues, configReportIssue{
			Code:     "setting_invalid",
			Severity: "error",
			Field:    "request_timeout_sec",
			Detail:   "must be greater than zero",
		})
	}
	if settings.MaxHistoryMessages <= 0 {
		issues = append(issues, configReportIssue{
			Code:     "setting_invalid",
			Severity: "error",
			Field:    "max_history_messages",
			Detail:   "must be greater than zero",
		})
	}
	if settings.MaxSteps <= 0 {
		issues = append(issues, configReportIssue{
			Code:     "setting_invalid",
			Severity: "error",
			Field:    "max_steps",
			Detail:   "must be greater than zero",
		})
	}
	return issues
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}

func maybeAddConfigInspectionHint(err error) error {
	if err == nil {
		return nil
	}
	if !looksLikeConfigInspectionCandidate(err.Error()) {
		return err
	}
	return fmt.Errorf("%w; run monet -show-config to inspect resolved config", err)
}

func printConfigTrustWarnings(out io.Writer, metadata config.Metadata) {
	if out == nil || len(metadata.TrustIssues) == 0 {
		return
	}
	for _, warning := range summarizeTrustIssues(metadata.TrustIssues) {
		fmt.Fprintf(out, "warning: %s\n", warning)
	}
}

func summarizeTrustIssues(issues []config.TrustIssue) []string {
	if len(issues) == 0 {
		return nil
	}
	grouped := make(map[string][]string)
	order := make([]string, 0, len(issues))
	for _, issue := range issues {
		path := strings.TrimSpace(issue.Path)
		if path == "" {
			continue
		}
		if _, ok := grouped[path]; !ok {
			order = append(order, path)
		}
		grouped[path] = append(grouped[path], strings.TrimSpace(issue.Field))
	}
	out := make([]string, 0, len(order))
	for _, path := range order {
		out = append(out, fmt.Sprintf(
			"ignored high-risk workspace config fields in %s: %s; move them to .monet.local.json, global config, explicit -config, environment variables, or flags",
			path,
			strings.Join(uniqueStrings(grouped[path]), ", "),
		))
	}
	return out
}

func looksLikeConfigInspectionCandidate(message string) bool {
	message = strings.TrimSpace(strings.ToLower(message))
	for _, fragment := range []string{
		"api key is not set",
		"base url is empty",
		"model is empty",
		"unsupported language",
		"unsupported color mode",
		"unsupported theme",
		"request timeout must be greater than zero",
		"max history messages must be greater than zero",
		"max steps must be greater than zero",
	} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

func loadNamedSkills(store *skills.Store, names []string) ([]skills.Skill, error) {
	if len(names) == 0 {
		return nil, nil
	}

	var out []skills.Skill
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if _, ok := seen[name]; ok {
			continue
		}
		skill, err := store.Load(name)
		if err != nil {
			return nil, err
		}
		out = append(out, skill)
		seen[name] = struct{}{}
	}
	return out, nil
}

func applySkillsToSession(session *agent.Session, selected []skills.Skill) {
	session.SetSystemAddition("skills", skills.BuildPrompt(selected))
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
