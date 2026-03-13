package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePathRejectsEscapes(t *testing.T) {
	root := t.TempDir()

	_, _, err := resolvePath(root, "../outside.txt")
	if err == nil {
		t.Fatal("expected escape to be rejected")
	}
}

func TestReplaceTextSingleOccurrence(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(target, []byte("alpha beta gamma"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewReplaceTextTool(root)
	args, err := json.Marshal(map[string]any{
		"path": "notes.txt",
		"old":  "beta",
		"new":  "delta",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("replace text: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != "alpha delta gamma" {
		t.Fatalf("unexpected content: %q", string(got))
	}
}

func TestSearchTextFindsMatches(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("world peace\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewSearchTextTool(root)
	args, err := json.Marshal(map[string]any{
		"query": "world",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("search text: %v", err)
	}
	if !strings.Contains(out, "a.txt:2:world") {
		t.Fatalf("expected first match, got: %s", out)
	}
	if !strings.Contains(out, "b.txt:1:world peace") {
		t.Fatalf("expected second match, got: %s", out)
	}
}
