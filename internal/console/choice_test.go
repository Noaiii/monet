package console

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"

	"monet/internal/i18n"
	"monet/internal/tools"
)

func TestChoicePrompterAcceptsNumberSelection(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	input := bytes.NewBufferString("2\n")
	var output bytes.Buffer
	prompter := NewChoicePrompter(NewBufferedLineInput(bufio.NewReader(input)), &output, true, messages, Theme{})

	selected, err := prompter.PromptChoice(context.Background(), "请选择方案", []tools.ChoiceOption{
		{ID: "minimal_fix", Label: "最小修复"},
		{ID: "refactor", Label: "顺手重构"},
	})
	if err != nil {
		t.Fatalf("prompt choice: %v", err)
	}
	if selected.ID != "refactor" {
		t.Fatalf("unexpected selection: %+v", selected)
	}
	if !strings.Contains(output.String(), "顺手重构") {
		t.Fatalf("expected choice output, got %q", output.String())
	}
}

func TestChoicePrompterRejectsNonInteractiveUse(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	prompter := NewChoicePrompter(nil, &bytes.Buffer{}, false, messages, Theme{})
	if _, err := prompter.PromptChoice(context.Background(), "请选择方案", []tools.ChoiceOption{
		{ID: "a", Label: "A"},
		{ID: "b", Label: "B"},
	}); err == nil {
		t.Fatal("expected non-interactive error")
	}
}

func TestChoicePrompterRunsPromptHooks(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	input := bytes.NewBufferString("1\n")
	prompter := NewChoicePrompter(NewBufferedLineInput(bufio.NewReader(input)), &bytes.Buffer{}, true, messages, Theme{})

	var beforeCalls int
	var afterCalls int
	prompter.SetPromptHooks(
		func() { beforeCalls++ },
		func() { afterCalls++ },
	)

	if _, err := prompter.PromptChoice(context.Background(), "请选择方案", []tools.ChoiceOption{
		{ID: "a", Label: "A"},
		{ID: "b", Label: "B"},
	}); err != nil {
		t.Fatalf("prompt choice: %v", err)
	}

	if beforeCalls != 1 || afterCalls != 1 {
		t.Fatalf("unexpected hook calls: before=%d after=%d", beforeCalls, afterCalls)
	}
}
