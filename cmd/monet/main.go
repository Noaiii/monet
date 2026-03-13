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

	"monet/internal/agent"
	"monet/internal/config"
	openai "monet/internal/llm/openai"
	"monet/internal/policy"
	"monet/internal/skills"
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
		prompt      = flag.String("prompt", "", "task prompt")
		model       = flag.String("model", env.Model, "model name")
		baseURL     = flag.String("base-url", env.BaseURL, "OpenAI-compatible API base URL")
		apiKey      = flag.String("api-key", env.APIKey, "API key (or use OPENAI_API_KEY)")
		autoApprove = flag.Bool("auto-approve", false, "automatically approve edit and shell actions")
		allowShell  = flag.Bool("allow-shell", false, "allow the agent to run shell commands")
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
	stdinReader := bufio.NewReader(os.Stdin)

	client := openai.NewClient(*baseURL, *apiKey, *model)
	agentTools := tools.Default(workspaceRoot, *allowShell)
	stdinIsTerminal := isTerminal(os.Stdin)
	runner := agent.New(agent.Config{
		RootDir:            workspaceRoot,
		MaxSteps:           *maxSteps,
		MaxHistoryMessages: *maxHistory,
		Client:             client,
		Tools:              agentTools,
		ApproverFactory: func() policy.Approver {
			return policy.NewCLIApprover(stdinReader, os.Stdout, stdinIsTerminal, *autoApprove)
		},
	})
	skillStore := skills.NewStore(skillRoot)
	loadedSkills, err := loadNamedSkills(skillStore, skillFlags)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch invocation.Mode {
	case modeInteractive:
		return runInteractive(ctx, runner, skillStore, loadedSkills, stdinReader, os.Stdout, os.Stderr)
	case modeOneShot:
		session := runner.NewSession()
		applySkillsToSession(session, loadedSkills)
		result, err := session.RunTurn(ctx, invocation.Prompt)
		if err != nil {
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

func runInteractive(ctx context.Context, runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill, reader *bufio.Reader, out io.Writer, errOut io.Writer) error {
	state := newInteractiveState(runner, skillStore, initialSkills)

	printInteractiveBanner(out, state.activeSkillNames())

	for {
		if ctx.Err() != nil {
			return nil
		}

		fmt.Fprint(out, "monet> ")
		line, err := readLine(reader)
		if err == io.EOF {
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
			return nil
		case "/help":
			printInteractiveHelp(out)
			continue
		case "/clear":
			state.resetSession()
			fmt.Fprintln(out, "会话已清空。")
			continue
		}

		handled, err := state.handleCommand(input, out)
		if err != nil {
			fmt.Fprintf(errOut, "error: %v\n\n", err)
			continue
		}
		if handled {
			continue
		}

		result, err := state.session.RunTurn(ctx, input)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Fprintf(errOut, "error: %v\n\n", err)
			continue
		}

		fmt.Fprintln(out, result)
		if !strings.HasSuffix(result, "\n") {
			fmt.Fprintln(out)
		}
	}
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		if err == io.EOF && line != "" {
			return line, nil
		}
		return "", err
	}
	return line, nil
}

func printInteractiveBanner(out io.Writer, activeSkills []string) {
	fmt.Fprintln(out, "Monet 交互模式")
	fmt.Fprintln(out, "输入问题后回车发送，/help 查看帮助，/clear 清空会话，/exit 退出。")
	if len(activeSkills) > 0 {
		fmt.Fprintf(out, "当前已启用 skill: %s\n", strings.Join(activeSkills, ", "))
	}
	fmt.Fprintln(out)
}

func printInteractiveHelp(out io.Writer) {
	fmt.Fprintln(out, "/help  查看帮助")
	fmt.Fprintln(out, "/clear 清空当前会话历史")
	fmt.Fprintln(out, "/skill list         列出可用 skills")
	fmt.Fprintln(out, "/skill show         查看当前启用的 skills")
	fmt.Fprintln(out, "/skill use <name>   启用一个 skill")
	fmt.Fprintln(out, "/skill clear        清空当前启用的 skills")
	fmt.Fprintln(out, "/exit  退出交互模式")
	fmt.Fprintln(out)
}

type interactiveState struct {
	runner          *agent.Agent
	session         *agent.Session
	skillStore      *skills.Store
	activeSkills    map[string]skills.Skill
	activeSkillList []string
}

func newInteractiveState(runner *agent.Agent, skillStore *skills.Store, initialSkills []skills.Skill) *interactiveState {
	state := &interactiveState{
		runner:       runner,
		session:      runner.NewSession(),
		skillStore:   skillStore,
		activeSkills: make(map[string]skills.Skill),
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
		return true, fmt.Errorf("skill command requires a subcommand: list, show, use, clear")
	}

	switch fields[1] {
	case "list":
		all, err := s.skillStore.List()
		if err != nil {
			return true, err
		}
		if len(all) == 0 {
			fmt.Fprintln(out, "没有发现可用的 skill。")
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
			fmt.Fprintln(out, "当前没有启用任何 skill。")
			fmt.Fprintln(out)
			return true, nil
		}
		fmt.Fprintf(out, "当前启用的 skill: %s\n\n", strings.Join(active, ", "))
		return true, nil
	case "clear":
		s.clearSkills()
		s.syncSkillPrompt()
		fmt.Fprintln(out, "已清空当前启用的 skills。")
		fmt.Fprintln(out)
		return true, nil
	case "use":
		if len(fields) < 3 {
			return true, fmt.Errorf("usage: /skill use <name>")
		}
		skill, err := s.skillStore.Load(fields[2])
		if err != nil {
			return true, err
		}
		s.activateSkill(skill)
		s.syncSkillPrompt()
		fmt.Fprintf(out, "已启用 skill: %s\n\n", skill.Name)
		return true, nil
	default:
		return true, fmt.Errorf("unknown skill subcommand %q", fields[1])
	}
}

func resolveSkillsRoot(workspaceRoot, configured string) string {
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
