package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"monet/internal/agent"
	"monet/internal/config"
	"monet/internal/console"
	"monet/internal/i18n"
	"monet/internal/llm"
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
	env := config.Load()

	var (
		root        = flag.String("root", ".", "workspace root")
		skillsDir   = flag.String("skills-dir", "skills", "skills directory, relative to the workspace root unless absolute")
		sessionFile = flag.String("session-file", "", "optional path to save session state for later resume")
		logFile     = flag.String("log-file", "", "optional JSONL task log file")
		resume      = flag.Bool("resume", false, "resume from the existing session file")
		language    = flag.String("lang", env.Language, "output language: zh or en")
		colorMode   = flag.String("color", env.ColorMode, "color mode: auto, always, never")
		themeName   = flag.String("theme", env.Theme, "interactive color theme: default, ocean, sunset")
		prompt      = flag.String("prompt", "", "task prompt")
		model       = flag.String("model", env.Model, "model name")
		baseURL     = flag.String("base-url", env.BaseURL, "OpenAI-compatible API base URL")
		apiKey      = flag.String("api-key", env.APIKey, "API key (or use OPENAI_API_KEY)")
		autoApprove = flag.Bool("auto-approve", false, "automatically approve edit and shell actions")
		allowShell  = flag.Bool("allow-shell", false, "allow the agent to run shell commands")
		reqTimeout  = flag.Int("request-timeout-sec", env.RequestTimeoutSec, "HTTP request timeout in seconds for provider calls")
		maxHistory  = flag.Int("max-history-messages", 12, "maximum recent messages to keep before compacting older history")
		maxSteps    = flag.Int("max-steps", 8, "maximum tool-call rounds")
	)
	var skillFlags stringListFlag
	flag.Var(&skillFlags, "skill", "activate a skill by name; can be repeated or comma-separated")
	flag.Parse()

	invocation, err := resolveInvocation(*prompt, flag.Args(), os.Stdin, isTerminal(os.Stdin))
	if err != nil {
		flag.Usage()
		return err
	}

	workspaceRoot, err := filepath.Abs(*root)
	if err != nil {
		return fmt.Errorf("resolve root: %w", err)
	}
	skillRoot := resolveSkillsRoot(workspaceRoot, *skillsDir)
	sessionPath := sessionstore.ResolvePath(workspaceRoot, *sessionFile)
	logPath := resolveOptionalPath(workspaceRoot, *logFile)
	stdinReader := bufio.NewReader(os.Stdin)
	stdinIsTerminal := isTerminal(os.Stdin)
	stdoutIsTerminal := isTerminal(os.Stdout)
	messages, err := i18n.New(*language)
	if err != nil {
		return err
	}
	theme, err := console.NewTheme(*colorMode, *themeName, stdoutIsTerminal)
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

	client := openai.NewClient(*baseURL, *apiKey, *model, time.Duration(*reqTimeout)*time.Second)
	choicePrompter := console.NewChoicePrompter(stdinReader, os.Stdout, stdinIsTerminal, messages, theme)
	agentTools := tools.Default(tools.Options{
		RootDir:        workspaceRoot,
		SkillsDir:      skillRoot,
		AllowShell:     *allowShell,
		ChoicePrompter: choicePrompter,
	})
	var reporter *console.EventReporter
	if invocation.Mode == modeInteractive && stdinIsTerminal {
		reporter = console.NewEventReporter(os.Stdout, messages, theme)
		reporter.SetAnimator(console.NewStatusAnimator(os.Stdout, theme))
	}
	eventSink := agent.NewMultiEventSink(
		logger,
		reporter,
	)
	runner := agent.New(agent.Config{
		RootDir:                   workspaceRoot,
		MaxSteps:                  *maxSteps,
		MaxHistoryMessages:        *maxHistory,
		OutputLanguageInstruction: messages.AssistantLanguageInstruction(),
		EnableStreaming:           reporter != nil && stdoutIsTerminal,
		Client:                    client,
		Tools:                     agentTools,
		EventSink:                 eventSink,
		ApproverFactory: func() policy.Approver {
			return policy.NewCLIApprover(stdinReader, os.Stdout, stdinIsTerminal, *autoApprove, messages)
		},
	})
	skillStore := skills.NewStore(skillRoot)
	explicitSkills, err := loadNamedSkills(skillStore, skillFlags)
	if err != nil {
		return err
	}
	initialSession, loadedSkills, err := sessionstore.PrepareInitialSession(runner, skillStore, explicitSkills, sessionPath, *resume)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch invocation.Mode {
	case modeInteractive:
		return runInteractive(ctx, runner, skillStore, loadedSkills, initialSession, sessionPath, messages, theme, reporter, stdinReader, os.Stdin, stdinIsTerminal, os.Stdout, os.Stderr)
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
		if err := sessionstore.Save(sessionPath, sessionstore.StateFromSession(session, loadedSkills)); err != nil {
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

func runInteractive(ctx context.Context, runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, sessionFile string, messages i18n.Messages, theme console.Theme, reporter *console.EventReporter, reader *bufio.Reader, inputFile *os.File, stdinIsTerminal bool, out io.Writer, errOut io.Writer) error {
	state := newInteractiveState(runner, skillStore, initialSkills, initialSession, messages)
	lineInput := console.NewLineInput(reader, inputFile, stdinIsTerminal)

	printInteractiveBanner(out, messages, theme, state.activeSkillNames())

	for {
		if ctx.Err() != nil {
			return nil
		}

		line, err := lineInput.ReadLine(theme.Prompt("monet> "), out)
		if err == io.EOF {
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			fmt.Fprintln(out)
			return nil
		}
		if err != nil {
			return fmt.Errorf("read interactive input: %w", err)
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}

		switch input {
		case "/exit", "/quit":
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			return nil
		case "/help":
			printInteractiveHelp(out, messages)
			continue
		case "/clear":
			state.resetSession()
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			fmt.Fprintln(out, messages.SessionCleared())
			continue
		}

		handled, err := state.handleCommand(input, out)
		if err != nil {
			printError(errOut, messages, theme, err)
			continue
		}
		if handled {
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			continue
		}

		var stopWaiting func()
		if reporter != nil {
			reporter.BeginTurn(nil)
		} else {
			stopWaiting = startWaitingNotice(out, messages, theme)
		}
		result, err := state.session.RunTurn(ctx, input)
		if stopWaiting != nil {
			stopWaiting()
		}
		if reporter != nil {
			reporter.EndTurn()
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if reporter == nil {
				printError(errOut, messages, theme, err)
			}
			continue
		}
		if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
			return err
		}

		if reporter != nil && reporter.StreamedAssistant() {
			printUsageSummary(out, messages, theme, state.session.LastTurnUsage(), state.session.CumulativeUsage())
			fmt.Fprintln(out)
			continue
		}

		printAssistantResult(out, messages, theme, result, state.session.LastTurnUsage(), state.session.CumulativeUsage())
		if !strings.HasSuffix(result, "\n") {
			fmt.Fprintln(out)
		}
	}
}

func startWaitingNotice(out io.Writer, messages i18n.Messages, theme console.Theme) func() {
	done := make(chan struct{})
	var once sync.Once

	go func() {
		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()

		select {
		case <-timer.C:
			fmt.Fprintln(out, theme.Info(messages.WaitingForResponse()))
		case <-done:
		}
	}()

	return func() {
		once.Do(func() {
			close(done)
		})
	}
}

func printInteractiveBanner(out io.Writer, messages i18n.Messages, theme console.Theme, activeSkills []string) {
	fmt.Fprintln(out, theme.Title(messages.InteractiveTitle()))
	fmt.Fprintln(out, theme.Muted(messages.InteractiveIntro()))
	if len(activeSkills) > 0 {
		fmt.Fprintln(out, theme.Info(messages.ActiveSkills(activeSkills)))
	}
	fmt.Fprintln(out)
}

func printInteractiveHelp(out io.Writer, messages i18n.Messages) {
	for _, line := range messages.HelpLines() {
		fmt.Fprintln(out, line)
	}
	fmt.Fprintln(out)
}

func printAssistantResult(out io.Writer, messages i18n.Messages, theme console.Theme, result string, turnUsage, cumulativeUsage llm.Usage) {
	fmt.Fprintln(out, theme.Assistant(messages.AssistantLabel()))
	fmt.Fprintln(out, result)
	printUsageSummary(out, messages, theme, turnUsage, cumulativeUsage)
}

func printUsageSummary(out io.Writer, messages i18n.Messages, theme console.Theme, turnUsage, cumulativeUsage llm.Usage) {
	if turnUsage.IsZero() && cumulativeUsage.IsZero() {
		return
	}
	fmt.Fprintln(out, theme.Usage(messages.UsageSummary(
		turnUsage.InputTokens,
		turnUsage.OutputTokens,
		turnUsage.TotalTokens,
		cumulativeUsage.InputTokens,
		cumulativeUsage.OutputTokens,
		cumulativeUsage.TotalTokens,
	)))
}

func printError(out io.Writer, messages i18n.Messages, theme console.Theme, err error) {
	summary := console.SummarizeFailure(messages, "", err.Error(), "")
	fmt.Fprintln(out, theme.Error(summary.Title))
	if summary.Reason != "" {
		fmt.Fprintln(out, theme.Warning(summary.Reason))
	}
	if summary.Suggestion != "" {
		fmt.Fprintln(out, theme.Info(summary.Suggestion))
	}
	fmt.Fprintln(out)
}

type interactiveState struct {
	runner          *agent.Agent
	session         *agent.Session
	skillStore      *skills.Store
	activeSkills    map[string]skills.Skill
	activeSkillList []string
	messages        i18n.Messages
}

func newInteractiveState(runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, messages i18n.Messages) *interactiveState {
	session := initialSession
	if session == nil {
		session = runner.NewSession()
	}

	state := &interactiveState{
		runner:       runner,
		session:      session,
		skillStore:   skillStore,
		activeSkills: make(map[string]skills.Skill),
		messages:     messages,
	}
	for _, skill := range initialSkills {
		state.activateSkill(skill)
	}
	state.syncSkillPrompt()
	return state
}

func (s *interactiveState) resetSession() {
	s.session = s.runner.NewSession()
	s.syncSkillPrompt()
}

func (s *interactiveState) activeSkillNames() []string {
	out := make([]string, 0, len(s.activeSkillList))
	out = append(out, s.activeSkillList...)
	return out
}

func (s *interactiveState) activeSkillSlice() []skills.Skill {
	out := make([]skills.Skill, 0, len(s.activeSkillList))
	for _, name := range s.activeSkillList {
		out = append(out, s.activeSkills[name])
	}
	return out
}

func (s *interactiveState) activateSkill(skill skills.Skill) {
	if _, ok := s.activeSkills[skill.Name]; ok {
		s.activeSkills[skill.Name] = skill
		return
	}

	s.activeSkills[skill.Name] = skill
	s.activeSkillList = append(s.activeSkillList, skill.Name)
}

func (s *interactiveState) clearSkills() {
	s.activeSkills = make(map[string]skills.Skill)
	s.activeSkillList = nil
}

func (s *interactiveState) syncSkillPrompt() {
	s.session.SetSystemAddition("skills", skills.BuildPrompt(s.activeSkillSlice()))
}

func (s *interactiveState) handleCommand(input string, out io.Writer) (bool, error) {
	if !strings.HasPrefix(input, "/skill") {
		return false, nil
	}

	fields := strings.Fields(input)
	if len(fields) < 2 {
		return true, errors.New(s.messages.SkillCommandUsageError())
	}

	switch fields[1] {
	case "list":
		all, err := s.skillStore.List()
		if err != nil {
			return true, err
		}
		if len(all) == 0 {
			fmt.Fprintln(out, s.messages.NoSkillsFound())
			fmt.Fprintln(out)
			return true, nil
		}
		for _, skill := range all {
			line := skill.Name
			if skill.Description != "" {
				line += " - " + skill.Description
			}
			fmt.Fprintln(out, line)
		}
		fmt.Fprintln(out)
		return true, nil
	case "show":
		active := s.activeSkillNames()
		if len(active) == 0 {
			fmt.Fprintln(out, s.messages.NoActiveSkills())
			fmt.Fprintln(out)
			return true, nil
		}
		fmt.Fprintf(out, "%s\n\n", s.messages.ActiveSkills(active))
		return true, nil
	case "clear":
		s.clearSkills()
		s.syncSkillPrompt()
		fmt.Fprintln(out, s.messages.SkillsCleared())
		fmt.Fprintln(out)
		return true, nil
	case "use":
		if len(fields) < 3 {
			return true, errors.New(s.messages.SkillUseUsage())
		}
		skill, err := s.skillStore.Load(fields[2])
		if err != nil {
			return true, err
		}
		s.activateSkill(skill)
		s.syncSkillPrompt()
		fmt.Fprintf(out, "%s\n\n", s.messages.SkillActivated(skill.Name))
		return true, nil
	default:
		return true, errors.New(s.messages.UnknownSkillSubcommand(fields[1]))
	}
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
