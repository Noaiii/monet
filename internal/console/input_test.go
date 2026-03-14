package console

import "testing"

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
