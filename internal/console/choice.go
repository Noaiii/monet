package console

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"monet/internal/i18n"
	"monet/internal/tools"
)

// UserPrompter keeps all tool-driven foreground prompts on the same shared
// input path so clarifications, choices, and approvals do not compete for stdin.
type UserPrompter struct {
	input       LineInput
	out         io.Writer
	interactive bool
	messages    i18n.Messages
	theme       Theme
	beforeInput func()
	afterInput  func()
}

// NewUserPrompter builds the shared foreground prompt handler used by tool
// calls that need direct user input during an interactive task.
func NewUserPrompter(input LineInput, out io.Writer, interactive bool, messages i18n.Messages, theme Theme) *UserPrompter {
	return &UserPrompter{
		input:       input,
		out:         out,
		interactive: interactive,
		messages:    messages,
		theme:       theme,
	}
}

func (p *UserPrompter) SetPromptHooks(beforeInput, afterInput func()) {
	if p == nil {
		return
	}
	p.beforeInput = beforeInput
	p.afterInput = afterInput
}

func (p *UserPrompter) PromptChoice(ctx context.Context, prompt string, options []tools.ChoiceOption) (tools.ChoiceOption, error) {
	if p == nil {
		return tools.ChoiceOption{}, errors.New("this action requires a user choice; rerun in interactive mode")
	}
	cleanup, err := p.beginPrompt(p.messages.ChoiceRequiredNonInteractive())
	if err != nil {
		return tools.ChoiceOption{}, err
	}
	defer cleanup()

	for {
		if err := ctx.Err(); err != nil {
			return tools.ChoiceOption{}, err
		}

		fmt.Fprintln(p.out, p.theme.Warning(p.messages.ChoiceHeader()))
		fmt.Fprintln(p.out, prompt)
		for i, option := range options {
			line := fmt.Sprintf("%d. %s", i+1, option.Label)
			if option.Description != "" {
				line += " - " + option.Description
			}
			line += fmt.Sprintf(" [%s]", option.ID)
			fmt.Fprintln(p.out, p.theme.Info(line))
		}
		line, err := p.input.ReadLine(p.theme.Prompt(p.messages.ChoicePrompt()), p.out)
		if err != nil && err != io.EOF {
			return tools.ChoiceOption{}, fmt.Errorf("read choice input: %w", err)
		}

		input := strings.TrimSpace(line)
		if selected, ok := matchChoice(input, options); ok {
			fmt.Fprintln(p.out, p.theme.Success(p.messages.ChoiceSelected(selected.Label)))
			fmt.Fprintln(p.out)
			return selected, nil
		}
		if err == io.EOF && input == "" {
			return tools.ChoiceOption{}, errors.New(p.messages.ChoiceRequiredNonInteractive())
		}

		fmt.Fprintln(p.out, p.theme.Error(p.messages.ChoiceInputRetry()))
		fmt.Fprintln(p.out)
	}
}

func (p *UserPrompter) PromptText(ctx context.Context, request tools.TextPromptRequest) (string, error) {
	if p == nil {
		return "", errors.New("this action requires user input; rerun in interactive mode")
	}
	cleanup, err := p.beginPrompt(p.messages.UserInputRequiredNonInteractive())
	if err != nil {
		return "", err
	}
	defer cleanup()

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		fmt.Fprintln(p.out, p.theme.Warning(p.messages.UserInputHeader()))
		fmt.Fprintln(p.out, request.Prompt)
		if guidance := strings.TrimSpace(request.Guidance); guidance != "" {
			fmt.Fprintln(p.out, p.theme.Muted(guidance))
		}
		line, err := p.input.ReadLine(p.theme.Prompt(p.messages.UserInputPrompt()), p.out)
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("read user input: %w", err)
		}

		answer := strings.TrimSpace(line)
		if answer != "" || request.AllowEmpty {
			fmt.Fprintln(p.out, p.theme.Success(p.messages.UserInputReceived()))
			fmt.Fprintln(p.out)
			return answer, nil
		}
		if err == io.EOF {
			return "", errors.New(p.messages.UserInputRequiredNonInteractive())
		}

		fmt.Fprintln(p.out, p.theme.Error(p.messages.UserInputRetry()))
		fmt.Fprintln(p.out)
	}
}

func (p *UserPrompter) beginPrompt(nonInteractiveMessage string) (func(), error) {
	if p == nil || !p.interactive || p.input == nil {
		return nil, errors.New(nonInteractiveMessage)
	}
	if p.beforeInput != nil {
		p.beforeInput()
	}
	return func() {
		if p.afterInput != nil {
			p.afterInput()
		}
	}, nil
}

func matchChoice(input string, options []tools.ChoiceOption) (tools.ChoiceOption, bool) {
	if input == "" {
		return tools.ChoiceOption{}, false
	}

	if index, err := strconv.Atoi(input); err == nil {
		if index >= 1 && index <= len(options) {
			return options[index-1], true
		}
	}

	for _, option := range options {
		if strings.EqualFold(strings.TrimSpace(option.ID), input) {
			return option, true
		}
		if strings.EqualFold(strings.TrimSpace(option.Label), input) {
			return option, true
		}
	}
	return tools.ChoiceOption{}, false
}
