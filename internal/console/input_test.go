package console

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

func TestLineEditorBackspaceASCII(t *testing.T) {
	editor := newLineEditor()
	for _, b := range []byte("ab") {
		editor.FeedByte(b)
	}

	action := editor.FeedByte(127)
	if action.EraseCells != 1 {
		t.Fatalf("expected one erased cell, got %d", action.EraseCells)
	}
	if got := editor.String(); got != "a" {
		t.Fatalf("expected remaining text %q, got %q", "a", got)
	}
}

func TestLineEditorBackspaceWideRune(t *testing.T) {
	editor := newLineEditor()
	for _, b := range []byte("你好") {
		editor.FeedByte(b)
	}

	action := editor.FeedByte(127)
	if action.EraseCells != 2 {
		t.Fatalf("expected two erased cells for wide rune, got %d", action.EraseCells)
	}
	if got := editor.String(); got != "你" {
		t.Fatalf("expected remaining text %q, got %q", "你", got)
	}
}

func TestLineEditorCtrlDEmptyReturnsEOF(t *testing.T) {
	editor := newLineEditor()
	action := editor.FeedByte(4)
	if !action.EOF {
		t.Fatal("expected EOF action")
	}
}

func TestSharedLineInputTryReadControlLineReadsBufferedLine(t *testing.T) {
	file := openTempTTYLikeFile(t)
	input := &SharedLineInput{
		reader:          bufio.NewReader(strings.NewReader("/status\n")),
		lineInput:       NewBufferedLineInput(nil),
		file:            file,
		stdinIsTerminal: true,
		lease:           make(chan struct{}, 1),
		ready: func(*os.File) bool {
			return true
		},
	}
	input.lease <- struct{}{}

	line, ok, err := input.TryReadControlLine()
	if err != nil {
		t.Fatalf("try read control line: %v", err)
	}
	if !ok {
		t.Fatal("expected control line to be available")
	}
	if line != "/status\n" {
		t.Fatalf("unexpected line: %q", line)
	}
}

func TestSharedLineInputTryReadControlLineReturnsWhenLeaseBusy(t *testing.T) {
	file := openTempTTYLikeFile(t)
	input := &SharedLineInput{
		reader:          bufio.NewReader(strings.NewReader("/status\n")),
		lineInput:       NewBufferedLineInput(nil),
		file:            file,
		stdinIsTerminal: true,
		lease:           make(chan struct{}, 1),
		ready: func(*os.File) bool {
			return true
		},
	}

	if _, ok, err := input.TryReadControlLine(); err != nil || ok {
		t.Fatalf("expected busy lease to skip read, ok=%v err=%v", ok, err)
	}
}

func openTempTTYLikeFile(t *testing.T) *os.File {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "stdin-ready")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	t.Cleanup(func() {
		file.Close()
	})
	return file
}
