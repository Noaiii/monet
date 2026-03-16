package main

import (
	"bufio"
	"context"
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

	invocation, err := resolveInvocation(*prompt, flag.Args(), os.Stdin, isTerminal(os.Stdin))
	if err != nil {
		flag.Usage()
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
	settings, _, err := config.Resolve(
		workspaceRoot,
		resolveOptionalPath(workspaceRoot, *configFile),
		chooseStringFlag(visited, "profile", *profileName, ""),
	)
	if err != nil {
		return err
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
	if err := validateRuntimeSettings(settings); err != nil {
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
		return err
	}
	theme, err := console.NewTheme(settings.ColorMode, settings.Theme, stdoutIsTerminal)
	if err != nil {
		return err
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
		return runInteractive(ctx, runner, skillStore, loadedSkills, initialSession, initialRuntime, sessionPath, messages, theme, reporter, tracker, sharedInput, stdinIsTerminal, os.Stdout, os.Stderr)
	case modeOneShot:
		session := initialSession
		if session == nil {
			session = runner.NewSession()
		}
		applySkillsToSession(session, loadedSkills)
		result, err := session.RunTurn(ctx, invocation.Prompt)
		if err != nil {
			return err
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
