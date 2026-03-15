package tools

import "testing"

func TestDefaultOmitsRunCommandWhenShellDisabled(t *testing.T) {
	tools := Default(Options{RootDir: t.TempDir()})
	if hasToolNamed(tools, "run_command") {
		t.Fatal("run_command should not be registered when shell access is disabled")
	}
	if !hasToolNamed(tools, "ask_user_input") {
		t.Fatal("ask_user_input should always be registered")
	}
	if !hasToolNamed(tools, "git_prepare_pr") {
		t.Fatal("git_prepare_pr should always be registered")
	}
}

func TestDefaultIncludesRunCommandWhenShellEnabled(t *testing.T) {
	tools := Default(Options{RootDir: t.TempDir(), AllowShell: true})
	if !hasToolNamed(tools, "run_command") {
		t.Fatal("run_command should be registered when shell access is enabled")
	}
}

func hasToolNamed(tools []Tool, name string) bool {
	for _, tool := range tools {
		if tool == nil {
			continue
		}
		if tool.Definition().Name == name {
			return true
		}
	}
	return false
}
