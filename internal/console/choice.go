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

type ChoicePrompter struct {
	input       LineInput
	out         io.Writer
	interactive bool
	messages    i18n.Messages
	theme       Theme
	beforeInput func()
	afterInput  func()
}

func NewChoicePrompter(input LineInput, out io.Writer, interactive bool, messages i18n.Messages, theme Theme) *ChoicePrompter {
	return &ChoicePrompter{
		input:       input,
		out:         out,
		interactive: interactive,
		messages:    messages,
		theme:       theme,
	}
}

func (p *ChoicePrompter) SetPromptHooks(beforeInput, afterInput func()) {
	if p == nil {
		return
	}
	p.beforeInput = beforeInput
	p.afterInput = afterInput
}

func (p *ChoicePrompter) PromptChoice(ctx context.Context, prompt string, options []tools.ChoiceOption) (tools.ChoiceOption, error) {
	if p == nil {
		return tools.ChoiceOption{}, fmt.Errorf("this action requires a user choice; rerun in interactive mode")
	}
	if !p.interactive || p.input == nil {
		return tools.ChoiceOption{}, errors.New(p.messages.ChoiceRequiredNonInteractive())
	}
	if p.beforeInput != nil {
		p.beforeInput()
	}
	defer func() {
		if p.afterInput != nil {
			p.afterInput()
		}
	}()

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
