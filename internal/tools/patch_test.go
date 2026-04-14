package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyPatchAddsFile(t *testing.T) {
	root := t.TempDir()
	tool := NewApplyPatchTool(root)

	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: greeting.txt",
			"+hello",
			"+world",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "greeting.txt"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != "hello\nworld\n" {
		t.Fatalf("unexpected content: %q", string(got))
	}
}

func TestApplyPatchUpdatesFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "main.go")
	if err := os.WriteFile(target, []byte("package main\n\nfunc main() {\n\tprintln(\"old\")\n}\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: main.go",
			"@@",
			" func main() {",
			"-\tprintln(\"old\")",
			"+\tprintln(\"new\")",
			" }",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(got), "println(\"new\")") {
		t.Fatalf("expected updated content, got: %q", string(got))
	}
}

func TestApplyPatchMovesFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "before.txt")
	if err := os.WriteFile(source, []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: before.txt",
			"*** Move to: after.txt",
			"@@",
			" alpha",
			"-beta",
			"+gamma",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatalf("expected source to be removed, got err=%v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "after.txt"))
	if err != nil {
		t.Fatalf("read moved file: %v", err)
	}
	if string(got) != "alpha\ngamma\n" {
		t.Fatalf("unexpected moved content: %q", string(got))
	}
}

func TestApplyPatchDeletesFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "obsolete.txt")
	if err := os.WriteFile(target, []byte("unused\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Delete File: obsolete.txt",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected file to be deleted, got err=%v", err)
	}
}

func TestApplyPatchRejectsAmbiguousUpdate(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dup.txt")
	if err := os.WriteFile(target, []byte("one\ntwo\none\ntwo\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: dup.txt",
			"@@",
			" one",
			"-two",
			"+THREE",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err == nil {
		t.Fatal("expected ambiguous patch to fail")
	}
}

func TestApplyPatchAcceptsUnprefixedAddFileLines(t *testing.T) {
	root := t.TempDir()
	tool := NewApplyPatchTool(root)

	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: tank_battle.html",
			"<!DOCTYPE html>",
			"<html lang=\"zh-CN\">",
			"<body></body>",
			"</html>",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "tank_battle.html"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(got), "<html lang=\"zh-CN\">") {
		t.Fatalf("unexpected content: %q", string(got))
	}
}

func TestApplyPatchRecoversMalformedJSONArgsWithTrailingAddFileContent(t *testing.T) {
	root := t.TempDir()
	tool := NewApplyPatchTool(root)

	args := json.RawMessage(`{"patch":"*** Begin Patch
*** Add File: tank_battle.html
*** End Patch

<!DOCTYPE html>
<html lang="zh-CN">
<body></body>
</html>`)

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "tank_battle.html"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	content := string(got)
	if !strings.Contains(content, "<!DOCTYPE html>") || !strings.Contains(content, "<body></body>") {
		t.Fatalf("unexpected recovered content: %q", content)
	}
}

func TestApplyPatchNormalizesRepeatedMalformedHeaders(t *testing.T) {
	root := t.TempDir()
	tool := NewApplyPatchTool(root)

	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"Add File: snake.html",
			"*** Begin Patch",
			"Add File: snake.html",
			"<!DOCTYPE html>",
			"<html lang=\"zh-CN\"></html>",
			"End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "snake.html"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(got), "<html lang=\"zh-CN\"></html>") {
		t.Fatalf("unexpected content: %q", string(got))
	}
}

func TestApplyPatchNormalizesMoveDirectiveHeader(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "before.txt")
	if err := os.WriteFile(source, []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"Begin Patch",
			"Update File: before.txt",
			"Move to: after.txt",
			"@@",
			" alpha",
			"-beta",
			"+gamma",
			"End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, "after.txt"))
	if err != nil {
		t.Fatalf("read moved file: %v", err)
	}
	if string(got) != "alpha\ngamma\n" {
		t.Fatalf("unexpected moved content: %q", string(got))
	}
}

func TestApplyPatchMatchesWhitespaceOnlyContextLines(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "demo.txt")
	if err := os.WriteFile(target, []byte("alpha\n    \nbeta\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: demo.txt",
			"@@",
			" alpha",
			" ",
			"-beta",
			"+gamma",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("apply patch: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != "alpha\n    \ngamma\n" {
		t.Fatalf("unexpected content: %q", string(got))
	}
}

func TestApplyPatchDoesNotRelaxIndentedNonBlankContext(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "demo.txt")
	if err := os.WriteFile(target, []byte("alpha\n    beta\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	tool := NewApplyPatchTool(root)
	args, err := json.Marshal(map[string]any{
		"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: demo.txt",
			"@@",
			" alpha",
			"-beta",
			"+gamma",
			"*** End Patch",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	if _, err := tool.Call(context.Background(), args); err == nil {
		t.Fatal("expected mismatched non-blank indentation to fail")
	}
}
