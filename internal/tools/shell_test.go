package tools

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestRunCommandUsesRequestedBashShell(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not available in PATH")
	}

	tool := NewRunCommandTool(t.TempDir(), true)
	args, err := json.Marshal(map[string]any{
		"command": `if [ -n "$BASH_VERSION" ]; then printf bash; else printf other; fi`,
		"shell":   "bash",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}

	out, err := tool.Call(context.Background(), args)
	if err != nil {
		t.Fatalf("run command: %v", err)
	}
	if !strings.Contains(out, "stdout:\nbash") {
		t.Fatalf("expected bash output, got %q", out)
	}
}

func TestRunCommandRejectsUnsupportedShell(t *testing.T) {
	tool := NewRunCommandTool(t.TempDir(), true)
	validator, ok := tool.(ArgumentValidator)
	if !ok {
		t.Fatal("run_command should validate arguments")
	}

	args := json.RawMessage(`{"command":"echo hi","shell":"fish"}`)
	if err := validator.ValidateArgs(args); err == nil {
		t.Fatal("expected unsupported shell error")
	}
}
