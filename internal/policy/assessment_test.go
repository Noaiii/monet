package policy

import (
	"strings"
	"testing"

	"monet/internal/i18n"
	"monet/internal/tools"
)

func TestAssessRunCommandReadOnly(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"git status"}`),
	})

	if assessment.Level != RiskLow {
		t.Fatalf("expected low risk, got %q", assessment.Level)
	}
	if assessment.RememberKey != "run_command:read_only" {
		t.Fatalf("unexpected remember key: %q", assessment.RememberKey)
	}
}

func TestAssessRunCommandDangerous(t *testing.T) {
	messages, err := i18n.New("en")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "run_command",
		Args:     []byte(`{"command":"rm -rf build"}`),
	})

	if assessment.Level != RiskHigh {
		t.Fatalf("expected high risk, got %q", assessment.Level)
	}
	if assessment.Reason == "" || assessment.RememberKey != "run_command:dangerous" {
		t.Fatalf("unexpected assessment: %+v", assessment)
	}
}

func TestAssessApplyPatchDeleteIsHighRisk(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "apply_patch",
		Args:     []byte(`{"patch":"*** Begin Patch\n*** Delete File: old.txt\n*** End Patch\n"}`),
	})

	if assessment.Level != RiskHigh {
		t.Fatalf("expected high risk, got %q", assessment.Level)
	}
	if assessment.RememberKey != "apply_patch:delete" {
		t.Fatalf("unexpected remember key: %q", assessment.RememberKey)
	}
}

func TestAssessGitAddScopedIsLowRisk(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "git_add",
		Args:     []byte(`{"paths":["cmd/monet/main.go","docs/requirements.md"]}`),
	})

	if assessment.Level != RiskLow {
		t.Fatalf("expected low risk, got %q", assessment.Level)
	}
	if assessment.Reason == "" {
		t.Fatalf("expected reason, got %+v", assessment)
	}
}

func TestAssessApplyPatchNormalizesMalformedHeaders(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "apply_patch",
		Args: []byte(`{"patch":"*** Begin Patch
Add File: snake.html
*** Begin Patch
Add File: snake.html
<!DOCTYPE html>
End Patch"}`),
	})

	if assessment.Level != RiskMedium {
		t.Fatalf("expected medium risk, got %q", assessment.Level)
	}
	if assessment.RememberKey != "apply_patch:edit" {
		t.Fatalf("unexpected remember key: %q", assessment.RememberKey)
	}
	if !strings.Contains(assessment.Summary, "*** Add File: snake.html") {
		t.Fatalf("expected normalized patch preview, got: %q", assessment.Summary)
	}
}

func TestAssessPermissionAskOverridesReason(t *testing.T) {
	messages, err := i18n.New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	assessment := Assess(messages, Request{
		ToolName: "read_file",
		Args:     []byte(`{"path":".env.production"}`),
		Permission: tools.PermissionDecision{
			Outcome:     tools.PermissionAsk,
			Level:       RiskHigh,
			Code:        tools.PermissionCodeSensitivePath,
			Paths:       []string{".env.production"},
			RememberKey: "permission:sensitive_path:.env.production",
		},
	})

	if assessment.Reason != messages.PermissionReasonSensitivePath() {
		t.Fatalf("unexpected permission reason: %q", assessment.Reason)
	}
	if !strings.Contains(assessment.Summary, ".env.production") {
		t.Fatalf("expected sensitive path summary, got %q", assessment.Summary)
	}
	if assessment.RememberKey != "permission:sensitive_path:.env.production" {
		t.Fatalf("unexpected remember key: %q", assessment.RememberKey)
	}
}
