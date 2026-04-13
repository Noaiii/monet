package tools

import (
	"context"
	"encoding/json"
	"testing"
)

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

func TestMetadataForBuiltInTools(t *testing.T) {
	readMeta := MetadataFor(NewReadFileTool(t.TempDir()))
	if !readMeta.ReadOnly || !readMeta.ConcurrencySafe || readMeta.RequiresApproval {
		t.Fatalf("unexpected read_file metadata: %+v", readMeta)
	}

	patchMeta := MetadataFor(NewApplyPatchTool(t.TempDir()))
	if patchMeta.ReadOnly || !patchMeta.Destructive || !patchMeta.RequiresApproval {
		t.Fatalf("unexpected apply_patch metadata: %+v", patchMeta)
	}
}

func TestReadFilePermissionProtectsControlPaths(t *testing.T) {
	decision, err := CheckPermission(context.Background(), NewReadFileTool(t.TempDir()), json.RawMessage(`{"path":".git/config"}`))
	if err != nil {
		t.Fatalf("check permission: %v", err)
	}
	if decision.Outcome != PermissionDeny || decision.Code != PermissionCodeProtectedPath {
		t.Fatalf("unexpected decision: %+v", decision)
	}
}

func TestReadFilePermissionAsksForSensitivePaths(t *testing.T) {
	decision, err := CheckPermission(context.Background(), NewReadFileTool(t.TempDir()), json.RawMessage(`{"path":".env.production"}`))
	if err != nil {
		t.Fatalf("check permission: %v", err)
	}
	if decision.Outcome != PermissionAsk || decision.Code != PermissionCodeSensitivePath {
		t.Fatalf("unexpected decision: %+v", decision)
	}
}

func TestApplyPatchPermissionProtectsSensitiveTargets(t *testing.T) {
	decision, err := CheckPermission(context.Background(), NewApplyPatchTool(t.TempDir()), json.RawMessage(`{"patch":"*** Begin Patch\n*** Update File: .monet/session.json\n@@\n-{}\n+{}\n*** End Patch\n"}`))
	if err != nil {
		t.Fatalf("check permission: %v", err)
	}
	if decision.Outcome != PermissionDeny || decision.Code != PermissionCodeProtectedPath {
		t.Fatalf("unexpected decision: %+v", decision)
	}
}

func TestApplyPatchPermissionAsksForSensitiveContent(t *testing.T) {
	decision, err := CheckPermission(context.Background(), NewApplyPatchTool(t.TempDir()), json.RawMessage(`{"patch":"*** Begin Patch\n*** Add File: secret.txt\n+OPENAI_API_KEY=secret\n*** End Patch\n"}`))
	if err != nil {
		t.Fatalf("check permission: %v", err)
	}
	if decision.Outcome != PermissionAsk || decision.Code != PermissionCodeSensitiveContent {
		t.Fatalf("unexpected decision: %+v", decision)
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
