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
	"strconv"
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
	var (
		root        = flag.String("root", ".", "workspace root")
		configFile  = flag.String("config", "", "optional config file path; defaults to ~/.config/monet/config.json and <root>/.monet.json when present")
		skillsDir   = flag.String("skills-dir", "", "skills directory, relative to the workspace root unless absolute")
		sessionFile = flag.String("session-file", "", "optional path to save session state for later resume")
		logFile     = flag.String("log-file", "", "optional JSONL task log file")
		resume      = flag.Bool("resume", false, "resume from the existing session file")
		language    = flag.String("lang", "", "output language: zh or en")
		colorMode   = flag.String("color", "", "color mode: auto, always, never")
		themeName   = flag.String("theme", "", "interactive color theme: default, ocean, sunset")
		prompt      = flag.String("prompt", "", "task prompt")
		model       = flag.String("model", "", "model name")
		baseURL     = flag.String("base-url", "", "OpenAI-compatible API base URL")
		apiKey      = flag.String("api-key", "", "API key (or use OPENAI_API_KEY)")
		autoApprove = flag.Bool("auto-approve", false, "automatically approve edit and shell actions")
		allowShell  = flag.Bool("allow-shell", false, "allow the agent to run shell commands")
		reqTimeout  = flag.Int("request-timeout-sec", 0, "HTTP request timeout in seconds for provider calls")
		maxHistory  = flag.Int("max-history-messages", 0, "maximum recent messages to keep before compacting older history")
		maxSteps    = flag.Int("max-steps", 0, "maximum tool-call rounds")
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
	// Config files and env vars establish defaults for repeated local usage; the
	// explicit flags visited below still win so one-off invocations stay
	// predictable.
	settings, _, err := config.Resolve(workspaceRoot, resolveOptionalPath(workspaceRoot, *configFile))
	if err != nil {
		return err
	}
	visited := visitedFlags()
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
	sharedInput := console.NewSharedLineInput(stdinReader, os.Stdin, stdinIsTerminal)
	choicePrompter := console.NewChoicePrompter(sharedInput, os.Stdout, stdinIsTerminal, messages, theme)
	agentTools := tools.Default(tools.Options{
		RootDir:        workspaceRoot,
		SkillsDir:      skillRoot,
		AllowShell:     settings.AllowShell,
		ChoicePrompter: choicePrompter,
	})
	var reporter *console.EventReporter
	var tracker *console.TaskTracker
	if invocation.Mode == modeInteractive && stdinIsTerminal {
		reporter = console.NewEventReporter(os.Stdout, messages, theme)
		reporter.SetAnimator(console.NewStatusAnimator(os.Stdout, theme))
		tracker = console.NewTaskTracker()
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
			return policy.NewCLIApprover(sharedInput, os.Stdout, stdinIsTerminal, settings.AutoApprove, messages)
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
		return runInteractive(ctx, runner, skillStore, loadedSkills, initialSession, sessionPath, messages, theme, reporter, tracker, sharedInput, stdinIsTerminal, os.Stdout, os.Stderr)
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

type interactiveTaskResult struct {
	result string
	err    error
}

type interactiveTask struct {
	cancel      context.CancelFunc
	done        chan interactiveTaskResult
	stopWaiting func()
}

type interactiveCommandResult struct {
	handled bool
	prompt  string
}

func runInteractive(ctx context.Context, runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, sessionFile string, messages i18n.Messages, theme console.Theme, reporter *console.EventReporter, tracker *console.TaskTracker, input *console.SharedLineInput, stdinIsTerminal bool, out io.Writer, errOut io.Writer) error {
	if !stdinIsTerminal {
		return runInteractiveSync(ctx, runner, skillStore, initialSkills, initialSession, sessionFile, messages, theme, reporter, tracker, input, out, errOut)
	}

	state := newInteractiveState(runner, skillStore, initialSkills, initialSession, messages, tracker)

	printInteractiveBanner(out, messages, theme, state.activeSkillNames())

	var (
		activeTask   *interactiveTask
		exitOnTask   bool
		queuedPrompt string
	)

	for {
		if activeTask == nil {
			if ctx.Err() != nil {
				if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
					return err
				}
				return nil
			}

			line, err := input.ReadLine(theme.Prompt("monet> "), out)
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

			nextTask, shouldReturn, err := handleIdleInteractiveInput(state, sessionFile, messages, theme, strings.TrimSpace(line), out, errOut)
			if err != nil {
				return err
			}
			if shouldReturn {
				return nil
			}
			if nextTask != "" {
				activeTask = startInteractiveTask(ctx, state, nextTask, reporter, out, messages, theme)
				exitOnTask = false
				queuedPrompt = ""
				fmt.Fprintln(out, theme.Muted(messages.TaskControlHint()))
				fmt.Fprintln(out)
			}
			continue
		}

		select {
		case <-ctx.Done():
			activeTask.cancel()
			result := <-activeTask.done
			finishInteractiveTask(activeTask, reporter)
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				return result.err
			}
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			return nil
		case result := <-activeTask.done:
			finishInteractiveTask(activeTask, reporter)
			activeTask = nil

			if result.err != nil {
				if errors.Is(result.err, context.Canceled) {
					fmt.Fprintln(out, theme.Warning(messages.TaskCancelled()))
					fmt.Fprintln(out)
				} else if reporter == nil {
					printError(errOut, messages, theme, result.err)
				}
				if strings.TrimSpace(queuedPrompt) != "" {
					queuedPrompt = ""
					fmt.Fprintln(out, theme.Warning(messages.TaskQueuedInputDroppedAfterError()))
					fmt.Fprintln(out)
				}
			} else {
				if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
					return err
				}

				if reporter != nil && reporter.StreamedAssistant() {
					printUsageSummary(out, messages, theme, state.session.LastTurnUsage(), state.session.CumulativeUsage())
					fmt.Fprintln(out)
				} else {
					printAssistantResult(out, messages, theme, result.result, state.session.LastTurnUsage(), state.session.CumulativeUsage())
					if !strings.HasSuffix(result.result, "\n") {
						fmt.Fprintln(out)
					}
				}
			}

			if exitOnTask {
				if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
					return err
				}
				return nil
			}
			if followUp := strings.TrimSpace(queuedPrompt); followUp != "" {
				queuedPrompt = ""
				fmt.Fprintln(out, theme.Info(messages.TaskContinuingQueuedInput()))
				fmt.Fprintln(out)
				activeTask = startInteractiveTask(ctx, state, followUp, reporter, out, messages, theme)
				fmt.Fprintln(out, theme.Muted(messages.TaskControlHint()))
				fmt.Fprintln(out)
			}
		case <-time.After(75 * time.Millisecond):
			// Poll only for complete control lines. Reading raw keystrokes here can
			// monopolize shared stdin and block approval / choice prompts that must
			// preempt the foreground control path.
			line, ok, err := input.TryReadControlLine()
			if !ok {
				continue
			}
			if err == io.EOF {
				activeTask.cancel()
				result := <-activeTask.done
				finishInteractiveTask(activeTask, reporter)
				if result.err != nil && !errors.Is(result.err, context.Canceled) {
					return result.err
				}
				if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
					return err
				}
				fmt.Fprintln(out)
				return nil
			}
			if err != nil {
				return fmt.Errorf("read interactive input: %w", err)
			}

			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "/") {
				handled, shouldExit, err := state.handleActiveCommand(line, out, theme, activeTask)
				if err != nil {
					printError(errOut, messages, theme, err)
					continue
				}
				if shouldExit {
					exitOnTask = true
				}
				if handled {
					continue
				}
				fmt.Fprintln(out, theme.Warning(messages.TaskBusyUseCommands()))
				fmt.Fprintln(out)
				continue
			}

			queuedPrompt = queueFollowUpInput(queuedPrompt, line)
			fmt.Fprintln(out, theme.Info(messages.TaskInputQueued()))
			fmt.Fprintln(out)
		}
	}
}

func runInteractiveSync(ctx context.Context, runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, sessionFile string, messages i18n.Messages, theme console.Theme, reporter *console.EventReporter, tracker *console.TaskTracker, input *console.SharedLineInput, out io.Writer, errOut io.Writer) error {
	state := newInteractiveState(runner, skillStore, initialSkills, initialSession, messages, tracker)

	printInteractiveBanner(out, messages, theme, state.activeSkillNames())

	for {
		if ctx.Err() != nil {
			return nil
		}

		line, err := input.ReadLine(theme.Prompt("monet> "), out)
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
			fmt.Fprintln(out)
			continue
		}

		command, err := state.handleCommand(input, out, theme)
		if err != nil {
			printError(errOut, messages, theme, err)
			continue
		}
		if command.handled {
			if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
				return err
			}
			continue
		}
		prompt := input
		if strings.TrimSpace(command.prompt) != "" {
			prompt = command.prompt
		}

		var stopWaiting func()
		if reporter != nil {
			reporter.BeginTurn(nil)
		} else {
			stopWaiting = startWaitingNotice(out, messages, theme)
		}
		result, err := state.session.RunTurn(ctx, prompt)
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

func handleIdleInteractiveInput(state *interactiveState, sessionFile string, messages i18n.Messages, theme console.Theme, input string, out io.Writer, errOut io.Writer) (string, bool, error) {
	if input == "" {
		return "", false, nil
	}

	switch input {
	case "/exit", "/quit":
		if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
			return "", false, err
		}
		return "", true, nil
	case "/help":
		printInteractiveHelp(out, messages)
		return "", false, nil
	case "/clear":
		state.resetSession()
		if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
			return "", false, err
		}
		fmt.Fprintln(out, messages.SessionCleared())
		fmt.Fprintln(out)
		return "", false, nil
	}

	command, err := state.handleCommand(input, out, theme)
	if err != nil {
		printError(errOut, messages, theme, err)
		return "", false, nil
	}
	if command.handled {
		if err := sessionstore.Save(sessionFile, sessionstore.StateFromSession(state.session, state.activeSkillSlice())); err != nil {
			return "", false, err
		}
		return "", false, nil
	}

	prompt := input
	if strings.TrimSpace(command.prompt) != "" {
		prompt = command.prompt
	}
	return prompt, false, nil
}

func finishInteractiveTask(task *interactiveTask, reporter *console.EventReporter) {
	if task == nil {
		return
	}
	if task.stopWaiting != nil {
		task.stopWaiting()
	}
	if reporter != nil {
		reporter.EndTurn()
	}
}

func queueFollowUpInput(existing, next string) string {
	next = strings.TrimSpace(next)
	if next == "" {
		return existing
	}
	if strings.TrimSpace(existing) == "" {
		return next
	}
	return existing + "\n" + next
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

func startInteractiveTask(ctx context.Context, state *interactiveState, prompt string, reporter *console.EventReporter, out io.Writer, messages i18n.Messages, theme console.Theme) *interactiveTask {
	taskCtx, cancel := context.WithCancel(ctx)
	task := &interactiveTask{
		cancel: cancel,
		done:   make(chan interactiveTaskResult, 1),
	}

	if reporter != nil {
		reporter.BeginTurn(nil)
	} else {
		task.stopWaiting = startWaitingNotice(out, messages, theme)
	}

	go func() {
		// Keep each task isolated behind its own cancellable context so /cancel and
		// Ctrl-C can stop the active turn without tearing down the whole CLI state.
		result, err := state.session.RunTurn(taskCtx, prompt)
		task.done <- interactiveTaskResult{
			result: result,
			err:    err,
		}
	}()

	return task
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
	tracker         *console.TaskTracker
}

func newInteractiveState(runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, messages i18n.Messages, tracker *console.TaskTracker) *interactiveState {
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
		tracker:      tracker,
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

func (s *interactiveState) handleCommand(input string, out io.Writer, theme console.Theme) (interactiveCommandResult, error) {
	if !strings.HasPrefix(input, "/") {
		return interactiveCommandResult{}, nil
	}

	fields := strings.Fields(input)
	if len(fields) == 0 {
		return interactiveCommandResult{handled: true}, nil
	}

	switch fields[0] {
	case "/status":
		printIdleStatus(out, s.messages, theme, s.session.PendingPlan())
		return interactiveCommandResult{handled: true}, nil
	case "/plan":
		return s.handlePlanCommand(fields, out, theme)
	case "/skill":
		return s.handleSkillCommand(fields, out)
	default:
		return interactiveCommandResult{}, nil
	}
}

func (s *interactiveState) handleActiveCommand(input string, out io.Writer, theme console.Theme, task *interactiveTask) (handled bool, shouldExit bool, err error) {
	switch strings.TrimSpace(input) {
	case "/status":
		printActiveStatus(out, s.messages, theme, snapshotTracker(s.tracker))
		return true, false, nil
	case "/cancel":
		task.cancel()
		fmt.Fprintln(out, theme.Warning(s.messages.TaskCancellationRequested()))
		fmt.Fprintln(out)
		return true, false, nil
	case "/help":
		printInteractiveHelp(out, s.messages)
		return true, false, nil
	case "/exit", "/quit":
		task.cancel()
		fmt.Fprintln(out, theme.Warning(s.messages.TaskCancellationRequested()))
		fmt.Fprintln(out)
		return true, true, nil
	default:
		if strings.HasPrefix(strings.TrimSpace(input), "/plan") {
			return true, false, errors.New(s.messages.PlanBusyCancelFirst())
		}
		return false, false, nil
	}
}

func (s *interactiveState) handleSkillCommand(fields []string, out io.Writer) (interactiveCommandResult, error) {
	if len(fields) < 2 {
		return interactiveCommandResult{handled: true}, errors.New(s.messages.SkillCommandUsageError())
	}

	switch fields[1] {
	case "list":
		all, err := s.skillStore.List()
		if err != nil {
			return interactiveCommandResult{handled: true}, err
		}
		if len(all) == 0 {
			fmt.Fprintln(out, s.messages.NoSkillsFound())
			fmt.Fprintln(out)
			return interactiveCommandResult{handled: true}, nil
		}
		for _, skill := range all {
			line := skill.Name
			if skill.Description != "" {
				line += " - " + skill.Description
			}
			fmt.Fprintln(out, line)
		}
		fmt.Fprintln(out)
		return interactiveCommandResult{handled: true}, nil
	case "show":
		active := s.activeSkillNames()
		if len(active) == 0 {
			fmt.Fprintln(out, s.messages.NoActiveSkills())
			fmt.Fprintln(out)
			return interactiveCommandResult{handled: true}, nil
		}
		fmt.Fprintf(out, "%s\n\n", s.messages.ActiveSkills(active))
		return interactiveCommandResult{handled: true}, nil
	case "clear":
		s.clearSkills()
		s.syncSkillPrompt()
		fmt.Fprintln(out, s.messages.SkillsCleared())
		fmt.Fprintln(out)
		return interactiveCommandResult{handled: true}, nil
	case "use":
		if len(fields) < 3 {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.SkillUseUsage())
		}
		skill, err := s.skillStore.Load(fields[2])
		if err != nil {
			return interactiveCommandResult{handled: true}, err
		}
		s.activateSkill(skill)
		s.syncSkillPrompt()
		fmt.Fprintf(out, "%s\n\n", s.messages.SkillActivated(skill.Name))
		return interactiveCommandResult{handled: true}, nil
	default:
		return interactiveCommandResult{handled: true}, errors.New(s.messages.UnknownSkillSubcommand(fields[1]))
	}
}

func (s *interactiveState) handlePlanCommand(fields []string, out io.Writer, theme console.Theme) (interactiveCommandResult, error) {
	if len(fields) < 2 {
		return interactiveCommandResult{handled: true}, errors.New(s.messages.PlanCommandUsageError())
	}

	switch fields[1] {
	case "show":
		printPlan(out, s.messages, theme, s.session.PendingPlan())
		return interactiveCommandResult{handled: true}, nil
	case "run":
		if s.session.PendingPlan() == nil {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.NoPendingPlan())
		}
		return interactiveCommandResult{prompt: s.messages.PlanRunPrompt()}, nil
	case "clear":
		s.session.ClearPendingPlan()
		fmt.Fprintln(out, theme.Info(s.messages.PlanCleared()))
		fmt.Fprintln(out)
		return interactiveCommandResult{handled: true}, nil
	case "skip":
		step, err := s.session.SkipNextPendingPlanStep()
		if err != nil {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.NoPendingPlan())
		}
		fmt.Fprintln(out, theme.Info(s.messages.PlanSkipped(step.Title)))
		printPlan(out, s.messages, theme, s.session.PendingPlan())
		return interactiveCommandResult{handled: true}, nil
	case "move":
		if len(fields) < 4 {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.PlanMoveUsage())
		}
		from, err := parsePlanIndex(fields[2])
		if err != nil {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.PlanMoveUsage())
		}
		to, err := parsePlanIndex(fields[3])
		if err != nil {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.PlanMoveUsage())
		}
		if err := s.session.MovePendingPlanStep(from, to); err != nil {
			return interactiveCommandResult{handled: true}, err
		}
		fmt.Fprintln(out, theme.Info(s.messages.PlanMoved(from, to)))
		printPlan(out, s.messages, theme, s.session.PendingPlan())
		return interactiveCommandResult{handled: true}, nil
	default:
		return interactiveCommandResult{handled: true}, errors.New(s.messages.PlanCommandUsageError())
	}
}

func parsePlanIndex(value string) (int, error) {
	index, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || index <= 0 {
		return 0, fmt.Errorf("invalid plan index")
	}
	return index, nil
}

func snapshotTracker(tracker *console.TaskTracker) console.TaskSnapshot {
	if tracker == nil {
		return console.TaskSnapshot{}
	}
	return tracker.Snapshot()
}

func printPlan(out io.Writer, messages i18n.Messages, theme console.Theme, plan *agent.ExecutionPlan) {
	if plan == nil || len(plan.Steps) == 0 {
		fmt.Fprintln(out, theme.Muted(messages.NoPendingPlan()))
		fmt.Fprintln(out)
		return
	}

	fmt.Fprintln(out, theme.Info(messages.PlanHeader()))
	fmt.Fprintln(out, theme.Muted(agent.RenderExecutionPlan(plan)))
	fmt.Fprintln(out)
}

func printIdleStatus(out io.Writer, messages i18n.Messages, theme console.Theme, plan *agent.ExecutionPlan) {
	fmt.Fprintln(out, theme.Info(messages.StatusHeader()))
	fmt.Fprintln(out, theme.Muted(messages.NoActiveTask()))
	if plan != nil && len(plan.Steps) > 0 {
		fmt.Fprintln(out, theme.Info(messages.PlanHeader()))
		fmt.Fprintln(out, theme.Muted(agent.RenderExecutionPlan(plan)))
	}
	fmt.Fprintln(out)
}

func printActiveStatus(out io.Writer, messages i18n.Messages, theme console.Theme, snapshot console.TaskSnapshot) {
	fmt.Fprintln(out, theme.Info(messages.StatusHeader()))
	if !snapshot.Active {
		fmt.Fprintln(out, theme.Muted(messages.NoActiveTask()))
		fmt.Fprintln(out)
		return
	}
	if snapshot.PlanIndex > 0 && snapshot.PlanTotal > 0 && strings.TrimSpace(snapshot.CurrentStep) != "" {
		fmt.Fprintln(out, theme.Muted(messages.StatusCurrentStep(snapshot.PlanIndex, snapshot.PlanTotal, snapshot.CurrentStep)))
	}
	if strings.TrimSpace(snapshot.ToolName) != "" {
		fmt.Fprintln(out, theme.Muted(messages.StatusCurrentTool(snapshot.ToolName)))
	}
	if strings.TrimSpace(snapshot.Plan) != "" {
		fmt.Fprintln(out, theme.Info(messages.PlanHeader()))
		fmt.Fprintln(out, theme.Muted(snapshot.Plan))
	}
	fmt.Fprintln(out)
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
