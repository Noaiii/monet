package console

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"monet/internal/agent"
	"monet/internal/contextmgr"
	"monet/internal/i18n"
	"monet/internal/llm"
	"monet/internal/sessionstore"
	"monet/internal/skills"
	"monet/internal/workspace"
)

type InteractiveOptions struct {
	Runner          *agent.Agent
	SkillStore      *skills.Store
	InitialSkills   []skills.Skill
	InitialSession  *agent.Session
	InitialRuntime  sessionstore.RuntimeState
	SessionFile     string
	Messages        i18n.Messages
	Theme           Theme
	Reporter        *EventReporter
	Tracker         *TaskTracker
	Input           *SharedLineInput
	StdinIsTerminal bool
	Out             io.Writer
	ErrOut          io.Writer
}

type interactiveTaskResult struct {
	result string
	err    error
}

type taskStopMode string

const (
	taskStopNone   taskStopMode = ""
	taskStopCancel taskStopMode = "cancel"
	taskStopPause  taskStopMode = "pause"
	taskStopExit   taskStopMode = "exit"
)

type interactiveTask struct {
	prompt      string
	cancel      context.CancelFunc
	done        chan interactiveTaskResult
	stopWaiting func()
	stopMode    taskStopMode
}

type interactiveCommandResult struct {
	handled           bool
	prompt            string
	resumeQueuedInput bool
}

type statusDisplayHints struct {
	queuedInput      string
	recoveryBoundary string
	recoveryHint     string
}

type recoveryPreference string

const (
	recoveryPreferenceNone     recoveryPreference = ""
	recoveryPreferenceContinue recoveryPreference = "continue"
	recoveryPreferenceRetry    recoveryPreference = "retry"
)

func (t *interactiveTask) requestStop(mode taskStopMode) {
	if t == nil {
		return
	}
	if t.stopMode == taskStopNone {
		t.stopMode = mode
	}
	if t.cancel != nil {
		t.cancel()
	}
}

// RunInteractive owns the interactive session loop so cmd/monet can stay an
// assembly layer while terminal control, session mutation, and task handoff
// evolve behind a package boundary.
func RunInteractive(ctx context.Context, opts InteractiveOptions) error {
	if !opts.StdinIsTerminal {
		return runInteractiveSync(ctx, opts)
	}

	state := newInteractiveState(opts.Runner, opts.SkillStore, opts.InitialSkills, opts.InitialSession, opts.InitialRuntime, opts.Messages, opts.Tracker)
	installCheckpointHook(opts.Tracker, opts.SessionFile, state)

	printInteractiveBanner(opts.Out, opts.Messages, opts.Theme, state.activeSkillNames())

	var (
		activeTask *interactiveTask
		exitOnTask bool
	)

	for {
		if activeTask == nil {
			if ctx.Err() != nil {
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
				return nil
			}

			line, err := opts.Input.ReadLine(opts.Theme.Prompt("monet> "), opts.Out)
			if err == io.EOF {
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
				fmt.Fprintln(opts.Out)
				return nil
			}
			if err != nil {
				return fmt.Errorf("read interactive input: %w", err)
			}

			nextTask, shouldReturn, resumeQueuedInput, err := handleIdleInteractiveInput(state, opts.SessionFile, opts.Messages, opts.Theme, strings.TrimSpace(line), opts.Out, opts.ErrOut)
			if err != nil {
				return err
			}
			if shouldReturn {
				return nil
			}
			if nextTask != "" {
				if !resumeQueuedInput {
					state.clearDeferredQueuedPrompt()
				}
				state.setRecoverablePrompt(nextTask)
				state.clearRecoveryPreference()
				state.session.ClearTaskRisks()
				state.session.PrimeTaskBrief(nextTask)
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
				activeTask = startInteractiveTask(ctx, state, nextTask, opts.Reporter, opts.Out, opts.Messages, opts.Theme)
				exitOnTask = false
				fmt.Fprintln(opts.Out, opts.Theme.Muted(opts.Messages.TaskControlHint()))
				fmt.Fprintln(opts.Out)
			}
			continue
		}

		select {
		case <-ctx.Done():
			activeTask.cancel()
			result := <-activeTask.done
			finishInteractiveTask(activeTask, opts.Reporter)
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				return result.err
			}
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			return nil
		case result := <-activeTask.done:
			finishInteractiveTask(activeTask, opts.Reporter)
			finishedTask := activeTask
			activeTask = nil

			if result.err != nil {
				state.setRecoverablePrompt(finishedTask.prompt)
				if errors.Is(result.err, context.Canceled) {
					switch finishedTask.stopMode {
					case taskStopPause:
						state.setRecoveryPreference(recoveryPreferenceContinue)
						if strings.TrimSpace(state.queuedStatusInput()) != "" {
							fmt.Fprintln(opts.Out, opts.Theme.Info(opts.Messages.TaskQueuedInputPreserved()))
						}
						fmt.Fprintln(opts.Out, opts.Theme.Warning(opts.Messages.TaskPaused()))
						printRecoveryHint(opts.Out, opts.Messages, opts.Theme, state)
						fmt.Fprintln(opts.Out)
					case taskStopExit:
						state.clearDeferredQueuedPrompt()
					default:
						state.setRecoveryPreference(recoveryPreferenceContinue)
						fmt.Fprintln(opts.Out, opts.Theme.Warning(opts.Messages.TaskCancelled()))
						printRecoveryHint(opts.Out, opts.Messages, opts.Theme, state)
						fmt.Fprintln(opts.Out)
					}
				} else if opts.Reporter == nil {
					state.setRecoveryPreference(state.recommendedRecoveryPreference())
					printInteractiveError(opts.ErrOut, opts.Messages, opts.Theme, result.err)
					printRecoveryHint(opts.ErrOut, opts.Messages, opts.Theme, state)
				} else {
					state.setRecoveryPreference(state.recommendedRecoveryPreference())
					printRecoveryHint(opts.Out, opts.Messages, opts.Theme, state)
				}
				if finishedTask.stopMode != taskStopPause && strings.TrimSpace(state.queuedStatusInput()) != "" {
					state.clearDeferredQueuedPrompt()
					fmt.Fprintln(opts.Out, opts.Theme.Warning(opts.Messages.TaskQueuedInputDroppedAfterError()))
					fmt.Fprintln(opts.Out)
				}
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
			} else {
				state.clearRecoverablePrompt()
				state.clearRecoverablePlan()
				state.clearRecoveryPreference()
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}

				if opts.Reporter != nil && opts.Reporter.StreamedAssistant() {
					printUsageSummary(opts.Out, opts.Messages, opts.Theme, state.session.LastTurnUsage(), state.session.CumulativeUsage())
					fmt.Fprintln(opts.Out)
				} else {
					printAssistantResult(opts.Out, opts.Messages, opts.Theme, result.result, state.session.LastTurnUsage(), state.session.CumulativeUsage())
					if !strings.HasSuffix(result.result, "\n") {
						fmt.Fprintln(opts.Out)
					}
				}
			}

			if exitOnTask {
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
				return nil
			}
			if result.err == nil {
				if followUp := strings.TrimSpace(state.takeDeferredQueuedPrompt()); followUp != "" {
					fmt.Fprintln(opts.Out, opts.Theme.Info(opts.Messages.TaskContinuingQueuedInput()))
					fmt.Fprintln(opts.Out)
					state.setRecoverablePrompt(followUp)
					state.clearRecoveryPreference()
					state.session.ClearTaskRisks()
					state.session.PrimeTaskBrief(followUp)
					if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
						return err
					}
					activeTask = startInteractiveTask(ctx, state, followUp, opts.Reporter, opts.Out, opts.Messages, opts.Theme)
					fmt.Fprintln(opts.Out, opts.Theme.Muted(opts.Messages.TaskControlHint()))
					fmt.Fprintln(opts.Out)
				}
			}
		case <-time.After(75 * time.Millisecond):
			// Poll only for complete control lines. Reading raw keystrokes here can
			// monopolize shared stdin and block approval / choice prompts that must
			// preempt the foreground control path.
			line, ok, err := opts.Input.TryReadControlLine()
			if !ok {
				continue
			}
			if err == io.EOF {
				activeTask.cancel()
				result := <-activeTask.done
				finishInteractiveTask(activeTask, opts.Reporter)
				if result.err != nil && !errors.Is(result.err, context.Canceled) {
					return result.err
				}
				if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
					return err
				}
				fmt.Fprintln(opts.Out)
				return nil
			}
			if err != nil {
				return fmt.Errorf("read interactive input: %w", err)
			}

			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			suspendReporterForInputEcho(opts.Reporter)
			echoInteractiveInput(opts.Out, opts.Theme, line)
			if strings.HasPrefix(line, "/") {
				handled, shouldExit, err := state.handleActiveCommand(line, opts.Out, opts.Theme, activeTask)
				if err != nil {
					printInteractiveError(opts.ErrOut, opts.Messages, opts.Theme, err)
					resumeReporterAfterInput(opts.Reporter, true)
					continue
				}
				if shouldExit {
					exitOnTask = true
				}
				if handled {
					resumeReporterAfterInput(opts.Reporter, !shouldExit)
					continue
				}
				fmt.Fprintln(opts.Out, opts.Theme.Warning(opts.Messages.TaskBusyUseCommands()))
				fmt.Fprintln(opts.Out)
				resumeReporterAfterInput(opts.Reporter, true)
				continue
			}

			state.setDeferredQueuedPrompt(queueFollowUpInput(state.queuedStatusInput(), line))
			_ = sessionstore.SaveRuntime(opts.SessionFile, state.runtimeSnapshot())
			fmt.Fprintln(opts.Out, opts.Theme.Info(opts.Messages.TaskInputQueued()))
			fmt.Fprintln(opts.Out)
			resumeReporterAfterInput(opts.Reporter, true)
		}
	}
}

func runInteractiveSync(ctx context.Context, opts InteractiveOptions) error {
	state := newInteractiveState(opts.Runner, opts.SkillStore, opts.InitialSkills, opts.InitialSession, opts.InitialRuntime, opts.Messages, opts.Tracker)
	installCheckpointHook(opts.Tracker, opts.SessionFile, state)

	printInteractiveBanner(opts.Out, opts.Messages, opts.Theme, state.activeSkillNames())

	for {
		if ctx.Err() != nil {
			return nil
		}

		line, err := opts.Input.ReadLine(opts.Theme.Prompt("monet> "), opts.Out)
		if err == io.EOF {
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			fmt.Fprintln(opts.Out)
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
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			return nil
		case "/help":
			printInteractiveHelp(opts.Out, opts.Messages)
			continue
		case "/clear":
			state.resetSession()
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			fmt.Fprintln(opts.Out, opts.Messages.SessionCleared())
			fmt.Fprintln(opts.Out)
			continue
		}

		command, err := state.handleCommand(input, opts.Out, opts.Theme)
		if err != nil {
			printInteractiveError(opts.ErrOut, opts.Messages, opts.Theme, err)
			continue
		}
		if command.handled {
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			continue
		}
		prompt := input
		if strings.TrimSpace(command.prompt) != "" {
			prompt = command.prompt
		}
		state.setRecoverablePrompt(prompt)
		state.clearRecoveryPreference()
		state.session.ClearTaskRisks()
		state.session.PrimeTaskBrief(prompt)
		if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
			return err
		}

		var stopWaiting func()
		if opts.Reporter != nil {
			opts.Reporter.BeginTurn(nil)
		} else {
			stopWaiting = startWaitingNotice(opts.Out, opts.Messages, opts.Theme)
		}
		result, err := state.session.RunTurn(ctx, prompt)
		if stopWaiting != nil {
			stopWaiting()
		}
		if opts.Reporter != nil {
			opts.Reporter.EndTurn()
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			state.setRecoverablePrompt(prompt)
			state.setRecoveryPreference(state.recommendedRecoveryPreference())
			state.session.PrimeTaskBrief(prompt)
			if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
				return err
			}
			if opts.Reporter == nil {
				printInteractiveError(opts.ErrOut, opts.Messages, opts.Theme, err)
				printRecoveryHint(opts.ErrOut, opts.Messages, opts.Theme, state)
			}
			continue
		}
		state.clearRecoverablePrompt()
		state.clearRecoverablePlan()
		state.clearRecoveryPreference()
		if err := saveInteractiveSession(opts.SessionFile, state); err != nil {
			return err
		}

		if opts.Reporter != nil && opts.Reporter.StreamedAssistant() {
			printUsageSummary(opts.Out, opts.Messages, opts.Theme, state.session.LastTurnUsage(), state.session.CumulativeUsage())
			fmt.Fprintln(opts.Out)
			continue
		}

		printAssistantResult(opts.Out, opts.Messages, opts.Theme, result, state.session.LastTurnUsage(), state.session.CumulativeUsage())
		if !strings.HasSuffix(result, "\n") {
			fmt.Fprintln(opts.Out)
		}
	}
}

func saveInteractiveSession(path string, state *interactiveState) error {
	return sessionstore.Save(path, sessionstore.StateFromSession(state.session, state.activeSkillSlice(), state.runtimeSnapshot()))
}

func installCheckpointHook(tracker *TaskTracker, sessionFile string, state *interactiveState) {
	if tracker == nil {
		return
	}
	tracker.SetCheckpointHook(func(event agent.Event) {
		state.applyCheckpointEvent(event)
		_ = sessionstore.SaveRuntime(sessionFile, state.runtimeSnapshot())
	})
}

func handleIdleInteractiveInput(state *interactiveState, sessionFile string, messages i18n.Messages, theme Theme, input string, out io.Writer, errOut io.Writer) (string, bool, bool, error) {
	if input == "" {
		return "", false, false, nil
	}

	switch input {
	case "/exit", "/quit":
		if err := saveInteractiveSession(sessionFile, state); err != nil {
			return "", false, false, err
		}
		return "", true, false, nil
	case "/help":
		printInteractiveHelp(out, messages)
		return "", false, false, nil
	case "/clear":
		state.resetSession()
		if err := saveInteractiveSession(sessionFile, state); err != nil {
			return "", false, false, err
		}
		fmt.Fprintln(out, messages.SessionCleared())
		fmt.Fprintln(out)
		return "", false, false, nil
	}

	command, err := state.handleCommand(input, out, theme)
	if err != nil {
		printInteractiveError(errOut, messages, theme, err)
		return "", false, false, nil
	}
	if command.handled {
		if err := saveInteractiveSession(sessionFile, state); err != nil {
			return "", false, false, err
		}
		return "", false, false, nil
	}

	prompt := input
	if strings.TrimSpace(command.prompt) != "" {
		prompt = command.prompt
	}
	return prompt, false, command.resumeQueuedInput, nil
}

func finishInteractiveTask(task *interactiveTask, reporter *EventReporter) {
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

func echoInteractiveInput(out io.Writer, theme Theme, line string) {
	fmt.Fprintf(out, "%s%s\n", theme.Prompt("monet> "), strings.TrimSpace(line))
}

func printRecoveryHint(out io.Writer, messages i18n.Messages, theme Theme, state *interactiveState) {
	if state == nil || !state.canContinue() {
		return
	}
	if boundary := strings.TrimSpace(state.recoveryBoundaryMessage()); boundary != "" {
		fmt.Fprintln(out, theme.Muted(boundary))
	}
	if hint := strings.TrimSpace(state.recoveryHintMessage()); hint != "" {
		fmt.Fprintln(out, theme.Info(hint))
	}
}

func suspendReporterForInputEcho(reporter *EventReporter) {
	if reporter == nil {
		return
	}
	reporter.SuspendStatusLine()
}

func resumeReporterAfterInput(reporter *EventReporter, taskStillRunning bool) {
	if reporter == nil || !taskStillRunning {
		return
	}
	reporter.ResumeStatusLine()
}

func startWaitingNotice(out io.Writer, messages i18n.Messages, theme Theme) func() {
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

func startInteractiveTask(ctx context.Context, state *interactiveState, prompt string, reporter *EventReporter, out io.Writer, messages i18n.Messages, theme Theme) *interactiveTask {
	taskCtx, cancel := context.WithCancel(ctx)
	task := &interactiveTask{
		prompt: strings.TrimSpace(prompt),
		cancel: cancel,
		done:   make(chan interactiveTaskResult, 1),
	}

	if reporter != nil {
		reporter.BeginTurn(nil)
	} else {
		task.stopWaiting = startWaitingNotice(out, messages, theme)
	}

	go func() {
		// Keep each task isolated behind its own cancellable context so /pause,
		// /cancel, and Ctrl-C can stop the active turn without tearing down the
		// whole CLI state.
		result, err := state.session.RunTurn(taskCtx, prompt)
		task.done <- interactiveTaskResult{
			result: result,
			err:    err,
		}
	}()

	return task
}

func printInteractiveBanner(out io.Writer, messages i18n.Messages, theme Theme, activeSkills []string) {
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

func printAssistantResult(out io.Writer, messages i18n.Messages, theme Theme, result string, turnUsage, cumulativeUsage llm.Usage) {
	fmt.Fprintln(out, theme.Assistant(messages.AssistantLabel()))
	fmt.Fprintln(out, result)
	printUsageSummary(out, messages, theme, turnUsage, cumulativeUsage)
}

func printUsageSummary(out io.Writer, messages i18n.Messages, theme Theme, turnUsage, cumulativeUsage llm.Usage) {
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

func printInteractiveError(out io.Writer, messages i18n.Messages, theme Theme, err error) {
	summary := SummarizeFailure(messages, "", err.Error(), "")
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
	// recoverablePrompt remembers the last prompt that can be safely reissued
	// after a failure or user-triggered cancellation.
	recoverablePrompt    string
	deferredQueuedPrompt string
	recoverablePlan      *agent.ExecutionPlan
	recoveryPreference   recoveryPreference
	messages             i18n.Messages
	tracker              *TaskTracker
}

func newInteractiveState(runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, initialSession *agent.Session, runtime sessionstore.RuntimeState, messages i18n.Messages, tracker *TaskTracker) *interactiveState {
	session := initialSession
	if session == nil {
		session = runner.NewSession()
	}
	if runtime.TaskBrief != nil {
		session.SetTaskBrief(runtime.TaskBrief)
	} else {
		session.PrimeTaskBrief(runtime.RecoverablePrompt)
	}
	if runtime.RecoverablePlan != nil {
		session.SetPendingPlan(runtime.RecoverablePlan)
	}

	state := &interactiveState{
		runner:               runner,
		session:              session,
		skillStore:           skillStore,
		activeSkills:         make(map[string]skills.Skill),
		recoverablePrompt:    strings.TrimSpace(runtime.RecoverablePrompt),
		deferredQueuedPrompt: strings.TrimSpace(runtime.DeferredQueuedPrompt),
		recoverablePlan:      clonePlan(runtime.RecoverablePlan),
		recoveryPreference:   normalizeRecoveryPreference(runtime.RecoveryPreference),
		messages:             messages,
		tracker:              tracker,
	}
	for _, skill := range initialSkills {
		state.activateSkill(skill)
	}
	state.syncSkillPrompt()
	return state
}

func (s *interactiveState) resetSession() {
	s.session = s.runner.NewSession()
	s.clearRecoverablePrompt()
	s.clearDeferredQueuedPrompt()
	s.clearRecoverablePlan()
	s.clearRecoveryPreference()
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

func (s *interactiveState) setRecoverablePrompt(prompt string) {
	s.recoverablePrompt = strings.TrimSpace(prompt)
}

func (s *interactiveState) clearRecoverablePrompt() {
	s.recoverablePrompt = ""
}

func (s *interactiveState) setDeferredQueuedPrompt(prompt string) {
	s.deferredQueuedPrompt = strings.TrimSpace(prompt)
}

func (s *interactiveState) takeDeferredQueuedPrompt() string {
	prompt := strings.TrimSpace(s.deferredQueuedPrompt)
	s.deferredQueuedPrompt = ""
	return prompt
}

func (s *interactiveState) clearDeferredQueuedPrompt() {
	s.deferredQueuedPrompt = ""
}

func (s *interactiveState) setRecoverablePlan(plan *agent.ExecutionPlan) {
	s.recoverablePlan = clonePlan(plan)
}

func (s *interactiveState) clearRecoverablePlan() {
	s.recoverablePlan = nil
}

func (s *interactiveState) setRecoveryPreference(pref recoveryPreference) {
	s.recoveryPreference = normalizeRecoveryPreference(string(pref))
}

func (s *interactiveState) clearRecoveryPreference() {
	s.recoveryPreference = recoveryPreferenceNone
}

func (s *interactiveState) applyCheckpointEvent(event agent.Event) {
	if s == nil {
		return
	}
	if event.PlanState != nil {
		s.setRecoverablePlan(event.PlanState)
	}
	if event.Type == "turn_error" {
		if s.session.PendingPlan() == nil {
			s.clearRecoverablePlan()
		}
		s.setRecoveryPreference(s.recommendedRecoveryPreference())
	}
}

func (s *interactiveState) runtimeSnapshot() sessionstore.RuntimeState {
	if s == nil {
		return sessionstore.RuntimeState{}
	}
	plan := s.session.PendingPlan()
	if plan == nil {
		plan = s.recoverablePlan
	}
	return sessionstore.RuntimeState{
		RecoverablePrompt:    strings.TrimSpace(s.recoverablePrompt),
		DeferredQueuedPrompt: strings.TrimSpace(s.deferredQueuedPrompt),
		RecoverablePlan:      clonePlan(plan),
		TaskBrief:            s.session.TaskBrief(),
		RecoveryPreference:   string(s.recoveryPreference),
	}
}

func (s *interactiveState) canContinue() bool {
	return strings.TrimSpace(s.recoverablePrompt) != "" || s.session.PendingPlan() != nil
}

func (s *interactiveState) hasRecoverablePrompt() bool {
	return strings.TrimSpace(s.recoverablePrompt) != ""
}

func (s *interactiveState) queuedStatusInput() string {
	return strings.TrimSpace(s.deferredQueuedPrompt)
}

func (s *interactiveState) recommendedRecoveryPreference() recoveryPreference {
	if s == nil || !s.canContinue() {
		return recoveryPreferenceNone
	}
	if s.session.PendingPlan() != nil || s.recoverablePlan != nil || s.queuedStatusInput() != "" {
		return recoveryPreferenceContinue
	}
	if s.hasRecoverablePrompt() {
		return recoveryPreferenceRetry
	}
	return recoveryPreferenceNone
}

func (s *interactiveState) recoveryHintMessage() string {
	if s == nil || !s.canContinue() {
		return ""
	}
	preference := s.recoveryPreference
	if preference == recoveryPreferenceNone {
		preference = s.recommendedRecoveryPreference()
	}
	switch preference {
	case recoveryPreferenceContinue:
		return s.messages.RecoveryHintContinue()
	case recoveryPreferenceRetry:
		return s.messages.RecoveryHintRetry()
	default:
		return s.messages.RecoveryHint()
	}
}

func (s *interactiveState) recoveryBoundaryMessage() string {
	if s == nil || !s.canContinue() {
		return ""
	}
	plan := s.session.PendingPlan()
	if plan == nil {
		plan = s.recoverablePlan
	}
	if plan != nil {
		if step := strings.TrimSpace(nextPlanBoundary(plan)); step != "" {
			return s.messages.RecoveryBoundaryPlan(step)
		}
	}
	if prompt := queuedInputPreview(s.recoverablePrompt); prompt != "" {
		return s.messages.RecoveryBoundaryPrompt(prompt)
	}
	return ""
}

func (s *interactiveState) workspaceStatus() (workspace.GitStatus, error) {
	if s == nil || s.runner == nil {
		return workspace.GitStatus{}, nil
	}
	return workspace.SnapshotGit(s.runner.RootDir())
}

func (s *interactiveState) continuePrompt() (string, error) {
	if s.session.PendingPlan() != nil {
		return s.messages.PlanRunPrompt(), nil
	}
	if strings.TrimSpace(s.recoverablePrompt) == "" {
		return "", errors.New(s.messages.NoContinuableTask())
	}
	return s.recoverablePrompt, nil
}

func (s *interactiveState) retryPrompt() (string, error) {
	if strings.TrimSpace(s.recoverablePrompt) == "" {
		return "", errors.New(s.messages.NoRetryAvailable())
	}
	return s.recoverablePrompt, nil
}

func (s *interactiveState) handleCommand(input string, out io.Writer, theme Theme) (interactiveCommandResult, error) {
	if !strings.HasPrefix(input, "/") {
		return interactiveCommandResult{}, nil
	}

	fields := strings.Fields(input)
	if len(fields) == 0 {
		return interactiveCommandResult{handled: true}, nil
	}

	switch fields[0] {
	case "/status":
		workspaceSnapshot, workspaceErr := s.workspaceStatus()
		printIdleStatus(out, s.messages, theme, s.session.TaskBrief(), s.session.PendingPlan(), s.session.LastContextReport(), s.session.CumulativeUsage(), workspaceSnapshot, workspaceErr, statusDisplayHints{
			queuedInput:      s.queuedStatusInput(),
			recoveryBoundary: s.recoveryBoundaryMessage(),
			recoveryHint:     s.recoveryHintMessage(),
		})
		return interactiveCommandResult{handled: true}, nil
	case "/continue":
		prompt, err := s.continuePrompt()
		if err != nil {
			return interactiveCommandResult{handled: true}, err
		}
		return interactiveCommandResult{prompt: prompt, resumeQueuedInput: true}, nil
	case "/retry":
		prompt, err := s.retryPrompt()
		if err != nil {
			return interactiveCommandResult{handled: true}, err
		}
		return interactiveCommandResult{prompt: prompt}, nil
	case "/pause", "/cancel":
		fmt.Fprintln(out, theme.Muted(s.messages.NoActiveTask()))
		fmt.Fprintln(out)
		return interactiveCommandResult{handled: true}, nil
	case "/plan":
		return s.handlePlanCommand(fields, out, theme)
	case "/skill":
		return s.handleSkillCommand(fields, out)
	default:
		return interactiveCommandResult{}, nil
	}
}

func (s *interactiveState) handleActiveCommand(input string, out io.Writer, theme Theme, task *interactiveTask) (handled bool, shouldExit bool, err error) {
	switch strings.TrimSpace(input) {
	case "/status":
		workspaceSnapshot, workspaceErr := s.workspaceStatus()
		printActiveStatus(out, s.messages, theme, s.session.TaskBrief(), s.session.LastContextReport(), snapshotTracker(s.tracker), s.session.CumulativeUsage(), workspaceSnapshot, workspaceErr, statusDisplayHints{
			queuedInput: s.queuedStatusInput(),
		})
		return true, false, nil
	case "/pause":
		task.requestStop(taskStopPause)
		fmt.Fprintln(out, theme.Warning(s.messages.TaskPauseRequested()))
		fmt.Fprintln(out)
		return true, false, nil
	case "/cancel":
		task.requestStop(taskStopCancel)
		fmt.Fprintln(out, theme.Warning(s.messages.TaskCancellationRequested()))
		fmt.Fprintln(out)
		return true, false, nil
	case "/help":
		printInteractiveHelp(out, s.messages)
		return true, false, nil
	case "/exit", "/quit":
		task.requestStop(taskStopExit)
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

func (s *interactiveState) handlePlanCommand(fields []string, out io.Writer, theme Theme) (interactiveCommandResult, error) {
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
		s.clearRecoverablePlan()
		fmt.Fprintln(out, theme.Info(s.messages.PlanCleared()))
		fmt.Fprintln(out)
		return interactiveCommandResult{handled: true}, nil
	case "skip":
		step, err := s.session.SkipNextPendingPlanStep()
		if err != nil {
			return interactiveCommandResult{handled: true}, errors.New(s.messages.NoPendingPlan())
		}
		s.setRecoverablePlan(s.session.PendingPlan())
		s.session.RecordTaskDecision(s.messages.PlanSkipped(step.Title))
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
		s.setRecoverablePlan(s.session.PendingPlan())
		s.session.RecordTaskDecision(s.messages.PlanMoved(from, to))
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

func snapshotTracker(tracker *TaskTracker) TaskSnapshot {
	if tracker == nil {
		return TaskSnapshot{}
	}
	return tracker.Snapshot()
}

func printPlan(out io.Writer, messages i18n.Messages, theme Theme, plan *agent.ExecutionPlan) {
	if plan == nil || len(plan.Steps) == 0 {
		fmt.Fprintln(out, theme.Muted(messages.NoPendingPlan()))
		fmt.Fprintln(out)
		return
	}

	fmt.Fprintln(out, theme.Info(messages.PlanHeader()))
	fmt.Fprintln(out, theme.Muted(agent.RenderExecutionPlan(plan)))
	fmt.Fprintln(out)
}

func printIdleStatus(out io.Writer, messages i18n.Messages, theme Theme, brief *agent.TaskBrief, plan *agent.ExecutionPlan, report *contextmgr.Report, usage llm.Usage, workspaceStatus workspace.GitStatus, workspaceErr error, hints statusDisplayHints) {
	fmt.Fprintln(out, theme.Info(messages.StatusHeader()))
	fmt.Fprintln(out, theme.Muted(messages.NoActiveTask()))
	printStatusUsage(out, messages, theme, usage)
	printWorkspaceStatus(out, messages, theme, workspaceStatus, workspaceErr)
	printContextReportStatus(out, messages, theme, report)
	printTaskBriefStatus(out, messages, theme, brief)
	if strings.TrimSpace(hints.recoveryBoundary) != "" {
		fmt.Fprintln(out, theme.Muted(hints.recoveryBoundary))
	}
	if strings.TrimSpace(hints.recoveryHint) != "" {
		fmt.Fprintln(out, theme.Info(hints.recoveryHint))
	}
	if preview := queuedInputPreview(hints.queuedInput); preview != "" {
		fmt.Fprintln(out, theme.Info(messages.StatusQueuedInput(preview)))
	}
	if plan != nil && len(plan.Steps) > 0 {
		fmt.Fprintln(out, theme.Info(messages.PlanHeader()))
		fmt.Fprintln(out, theme.Muted(agent.RenderExecutionPlan(plan)))
	}
	fmt.Fprintln(out)
}

func printActiveStatus(out io.Writer, messages i18n.Messages, theme Theme, brief *agent.TaskBrief, report *contextmgr.Report, snapshot TaskSnapshot, usage llm.Usage, workspaceStatus workspace.GitStatus, workspaceErr error, hints statusDisplayHints) {
	fmt.Fprintln(out, theme.Info(messages.StatusHeader()))
	printStatusUsage(out, messages, theme, usage)
	printWorkspaceStatus(out, messages, theme, workspaceStatus, workspaceErr)
	printContextReportStatus(out, messages, theme, report)
	printTaskBriefStatus(out, messages, theme, brief)
	if !snapshot.Active {
		fmt.Fprintln(out, theme.Muted(messages.NoActiveTask()))
		fmt.Fprintln(out)
		return
	}
	if phase := statusPhaseLine(messages, snapshot); phase != "" {
		fmt.Fprintln(out, theme.Muted(phase))
	}
	if snapshot.Phase == "delegate" && strings.TrimSpace(snapshot.CurrentStep) != "" {
		fmt.Fprintln(out, theme.Muted(messages.StatusCurrentDelegate(snapshot.CurrentStep)))
	}
	if runtimeErr := strings.TrimSpace(snapshot.LastError); runtimeErr != "" {
		fmt.Fprintln(out, theme.Warning(messages.StatusRuntimeError(runtimeErr)))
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
	if preview := queuedInputPreview(hints.queuedInput); preview != "" {
		fmt.Fprintln(out, theme.Info(messages.StatusQueuedInput(preview)))
	}
	fmt.Fprintln(out)
}

func printContextReportStatus(out io.Writer, messages i18n.Messages, theme Theme, report *contextmgr.Report) {
	if report == nil {
		return
	}
	if report.Stage != contextmgr.WaterlineNormal || report.Changed() {
		fmt.Fprintln(out, theme.Muted(messages.StatusContextWaterline(string(report.Stage))))
	}
	if report.Changed() {
		fmt.Fprintln(out, theme.Muted(messages.StatusContextCompaction(
			report.OriginalMessages,
			report.FinalMessages,
			report.OriginalEstimatedRunes,
			report.FinalEstimatedRunes,
			report.TrimmedToolOutputs,
			report.FoldedToolRounds,
			report.DeduplicatedFailures,
			report.SummaryLines,
		)))
	}
}

func printTaskBriefStatus(out io.Writer, messages i18n.Messages, theme Theme, brief *agent.TaskBrief) {
	if brief == nil {
		return
	}
	if objective := strings.TrimSpace(brief.Objective); objective != "" {
		fmt.Fprintln(out, theme.Info(messages.StatusTaskObjective(objective)))
	}
	for index := len(brief.Constraints) - 1; index >= 0; index-- {
		constraint := strings.TrimSpace(brief.Constraints[index])
		if constraint == "" {
			continue
		}
		fmt.Fprintln(out, theme.Muted(messages.StatusTaskConstraint(constraint)))
		break
	}
	for index := len(brief.Decisions) - 1; index >= 0; index-- {
		decision := strings.TrimSpace(brief.Decisions[index])
		if decision == "" {
			continue
		}
		fmt.Fprintln(out, theme.Muted(messages.StatusTaskDecision(decision)))
		break
	}
	for index := len(brief.Progress) - 1; index >= 0; index-- {
		progress := strings.TrimSpace(brief.Progress[index])
		if progress == "" {
			continue
		}
		fmt.Fprintln(out, theme.Muted(messages.StatusTaskProgress(progress)))
		break
	}
	for _, risk := range brief.Risks {
		risk = strings.TrimSpace(risk)
		if risk == "" {
			continue
		}
		fmt.Fprintln(out, theme.Warning(messages.StatusTaskRisk(risk)))
		break
	}
	if nextStep := strings.TrimSpace(brief.NextStep); nextStep != "" {
		fmt.Fprintln(out, theme.Muted(messages.StatusTaskNextStep(nextStep)))
	}
}

func normalizeRecoveryPreference(value string) recoveryPreference {
	switch strings.TrimSpace(value) {
	case string(recoveryPreferenceContinue):
		return recoveryPreferenceContinue
	case string(recoveryPreferenceRetry):
		return recoveryPreferenceRetry
	default:
		return recoveryPreferenceNone
	}
}

func nextPlanBoundary(plan *agent.ExecutionPlan) string {
	if plan == nil {
		return ""
	}
	for index, step := range plan.Steps {
		if step.Status == "" || step.Status == "pending" || step.Status == "in_progress" || step.Status == "failed" {
			title := strings.TrimSpace(step.Title)
			if title == "" {
				continue
			}
			return fmt.Sprintf("%d/%d %s", index+1, len(plan.Steps), title)
		}
	}
	return ""
}

// queuedInputPreview keeps /status compact by collapsing multi-line follow-up
// input into a single short preview instead of echoing the full queued prompt.
func queuedInputPreview(input string) string {
	compacted := strings.Join(strings.Fields(strings.TrimSpace(input)), " ")
	if compacted == "" {
		return ""
	}
	runes := []rune(compacted)
	if len(runes) <= 48 {
		return compacted
	}
	return string(runes[:48]) + "..."
}

func statusPhaseLine(messages i18n.Messages, snapshot TaskSnapshot) string {
	switch snapshot.Phase {
	case "model":
		return messages.StatusPhaseWaitingModel()
	case "planning":
		return messages.StatusPhasePlanning()
	case "assistant":
		return messages.StatusPhaseAssistant()
	case "tool":
		if strings.TrimSpace(snapshot.ToolName) != "" {
			return messages.StatusPhaseTool(snapshot.ToolName)
		}
		return messages.StatusPhaseRunning()
	case "delegate":
		return messages.StatusPhaseDelegate()
	case "plan_step":
		return messages.StatusPhasePlanStep()
	case "running":
		return messages.StatusPhaseRunning()
	default:
		return ""
	}
}

func printStatusUsage(out io.Writer, messages i18n.Messages, theme Theme, usage llm.Usage) {
	if usage.IsZero() {
		return
	}
	fmt.Fprintln(out, theme.Usage(messages.StatusUsageSummary(
		usage.InputTokens,
		usage.OutputTokens,
		usage.TotalTokens,
	)))
}

func printWorkspaceStatus(out io.Writer, messages i18n.Messages, theme Theme, snapshot workspace.GitStatus, snapshotErr error) {
	if snapshotErr != nil {
		fmt.Fprintln(out, theme.Warning(messages.StatusWorkspaceUnavailable(snapshotErr.Error())))
		return
	}
	if !snapshot.Available {
		return
	}
	if snapshot.Detached {
		fmt.Fprintln(out, theme.Warning(messages.StatusDetachedHead()))
	} else if strings.TrimSpace(snapshot.Branch) != "" {
		fmt.Fprintln(out, theme.Muted(messages.StatusBranch(snapshot.Branch)))
	}
	if snapshot.Dirty() {
		fmt.Fprintln(out, theme.Warning(messages.StatusWorkspaceDirty(snapshot.Staged, snapshot.Modified, snapshot.Untracked)))
		return
	}
	fmt.Fprintln(out, theme.Success(messages.StatusWorkspaceClean()))
}

func clonePlan(plan *agent.ExecutionPlan) *agent.ExecutionPlan {
	if plan == nil {
		return nil
	}
	cloned := &agent.ExecutionPlan{
		Raw: plan.Raw,
	}
	if len(plan.Steps) > 0 {
		cloned.Steps = make([]agent.ExecutionPlanStep, len(plan.Steps))
		copy(cloned.Steps, plan.Steps)
	}
	return cloned
}
