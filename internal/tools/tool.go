package tools

import (
	"context"
	"encoding/json"
	"strings"

	"monet/internal/llm"
)

type Tool interface {
	Definition() llm.ToolDef
	Call(ctx context.Context, args json.RawMessage) (string, error)
}

type ArgumentValidator interface {
	ValidateArgs(args json.RawMessage) error
}

// ArgumentNormalizer lets a tool repair or canonicalize near-valid arguments
// before approval, validation, and execution all consume the same payload.
type ArgumentNormalizer interface {
	NormalizeArgs(args json.RawMessage) (json.RawMessage, error)
}

// Metadata captures stable tool attributes that other layers can consume for
// approval, delegated execution, and UI decisions without hardcoding per-tool
// behavior in multiple places.
type Metadata struct {
	UserFacingName   string
	ReadOnly         bool
	Destructive      bool
	ConcurrencySafe  bool
	RequiresApproval bool
}

type MetadataProvider interface {
	Metadata() Metadata
}

type PermissionOutcome string

const (
	PermissionPassthrough PermissionOutcome = "passthrough"
	PermissionAllow       PermissionOutcome = "allow"
	PermissionAsk         PermissionOutcome = "ask"
	PermissionDeny        PermissionOutcome = "deny"
)

const (
	PermissionCodeProtectedPath    = "protected_path"
	PermissionCodeSensitivePath    = "sensitive_path"
	PermissionCodeSensitiveContent = "sensitive_content"
)

// PermissionDecision lets a tool do local safety checks before the outer
// approval policy decides whether to allow, ask, or reject the action.
type PermissionDecision struct {
	Outcome     PermissionOutcome
	Level       string
	Code        string
	Paths       []string
	RememberKey string
}

type PermissionChecker interface {
	CheckPermission(ctx context.Context, args json.RawMessage) (PermissionDecision, error)
}

type PermissionCheckerFunc func(ctx context.Context, args json.RawMessage) (PermissionDecision, error)

func (f PermissionCheckerFunc) CheckPermission(ctx context.Context, args json.RawMessage) (PermissionDecision, error) {
	if f == nil {
		return PermissionDecision{Outcome: PermissionPassthrough}, nil
	}
	return f(ctx, args)
}

type Spec struct {
	Metadata Metadata
	Checker  PermissionChecker
}

type describedTool struct {
	base     Tool
	metadata Metadata
	checker  PermissionChecker
}

func WithSpec(base Tool, spec Spec) Tool {
	if base == nil {
		return nil
	}
	return &describedTool{
		base:     base,
		metadata: spec.Metadata,
		checker:  spec.Checker,
	}
}

func (t *describedTool) Definition() llm.ToolDef {
	return t.base.Definition()
}

func (t *describedTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	return t.base.Call(ctx, args)
}

func (t *describedTool) ValidateArgs(args json.RawMessage) error {
	if validator, ok := t.base.(ArgumentValidator); ok {
		return validator.ValidateArgs(args)
	}
	return nil
}

func (t *describedTool) NormalizeArgs(args json.RawMessage) (json.RawMessage, error) {
	if normalizer, ok := t.base.(ArgumentNormalizer); ok {
		return normalizer.NormalizeArgs(args)
	}
	return args, nil
}

func (t *describedTool) Metadata() Metadata {
	return normalizeMetadata(t.base.Definition().Name, mergeMetadata(fallbackMetadata(t.base.Definition().Name), t.metadata))
}

func (t *describedTool) CheckPermission(ctx context.Context, args json.RawMessage) (PermissionDecision, error) {
	if t.checker != nil {
		decision, err := t.checker.CheckPermission(ctx, args)
		return normalizePermissionDecision(decision), err
	}
	if checker, ok := t.base.(PermissionChecker); ok {
		decision, err := checker.CheckPermission(ctx, args)
		return normalizePermissionDecision(decision), err
	}
	return PermissionDecision{Outcome: PermissionPassthrough}, nil
}

type ChoiceOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type ChoicePrompter interface {
	PromptChoice(ctx context.Context, prompt string, options []ChoiceOption) (ChoiceOption, error)
}

// TextPromptRequest describes a single-line clarification that must be
// answered synchronously before the current tool loop can continue.
type TextPromptRequest struct {
	Prompt     string `json:"prompt"`
	Guidance   string `json:"guidance,omitempty"`
	AllowEmpty bool   `json:"allow_empty,omitempty"`
}

// TextPrompter collects a short free-form clarification from the user.
type TextPrompter interface {
	PromptText(ctx context.Context, request TextPromptRequest) (string, error)
}

// UserPrompter groups the interactive prompts that tools can use without
// depending on console-specific implementation details.
type UserPrompter interface {
	ChoicePrompter
	TextPrompter
}

type Options struct {
	RootDir      string
	SkillsDir    string
	AllowShell   bool
	UserPrompter UserPrompter
}

func MetadataFor(tool Tool) Metadata {
	if tool == nil {
		return Metadata{}
	}
	if provider, ok := tool.(MetadataProvider); ok {
		return normalizeMetadata(tool.Definition().Name, mergeMetadata(fallbackMetadata(tool.Definition().Name), provider.Metadata()))
	}
	return normalizeMetadata(tool.Definition().Name, fallbackMetadata(tool.Definition().Name))
}

func CheckPermission(ctx context.Context, tool Tool, args json.RawMessage) (PermissionDecision, error) {
	if tool == nil {
		return PermissionDecision{Outcome: PermissionPassthrough}, nil
	}
	if checker, ok := tool.(PermissionChecker); ok {
		decision, err := checker.CheckPermission(ctx, args)
		return normalizePermissionDecision(decision), err
	}
	return PermissionDecision{Outcome: PermissionPassthrough}, nil
}

func Default(opts Options) []Tool {
	tools := []Tool{
		NewListFilesTool(opts.RootDir),
		NewReadFileTool(opts.RootDir),
		NewSearchTextTool(opts.RootDir),
		NewListSkillResourcesTool(opts.SkillsDir),
		NewReadSkillResourceTool(opts.SkillsDir),
		NewGitStatusTool(opts.RootDir),
		NewGitDiffTool(opts.RootDir),
		NewGitPreparePRTool(opts.RootDir),
		NewGitAddTool(opts.RootDir),
		NewGitCommitTool(opts.RootDir),
		NewApplyPatchTool(opts.RootDir),
		NewAskUserInputTool(opts.UserPrompter),
		NewAskUserChoiceTool(opts.UserPrompter),
	}

	// Keep shell execution opt-in at the capability boundary so the model never
	// plans around run_command unless the user explicitly enabled it.
	if opts.AllowShell {
		tools = append(tools, NewRunCommandTool(opts.RootDir, true))
	}

	return tools
}

func fallbackMetadata(name string) Metadata {
	switch strings.TrimSpace(name) {
	case "list_files":
		return Metadata{UserFacingName: "list files", ReadOnly: true, ConcurrencySafe: true}
	case "read_file":
		return Metadata{UserFacingName: "read file", ReadOnly: true, ConcurrencySafe: true}
	case "search_text":
		return Metadata{UserFacingName: "search text", ReadOnly: true, ConcurrencySafe: true}
	case "list_skill_resources":
		return Metadata{UserFacingName: "list skill resources", ReadOnly: true, ConcurrencySafe: true}
	case "read_skill_resource":
		return Metadata{UserFacingName: "read skill resource", ReadOnly: true, ConcurrencySafe: true}
	case "git_status":
		return Metadata{UserFacingName: "git status", ReadOnly: true, ConcurrencySafe: true}
	case "git_diff":
		return Metadata{UserFacingName: "git diff", ReadOnly: true, ConcurrencySafe: true}
	case "git_prepare_pr":
		return Metadata{UserFacingName: "prepare pull request", ReadOnly: true, ConcurrencySafe: true}
	case "apply_patch":
		return Metadata{UserFacingName: "apply patch", Destructive: true, RequiresApproval: true}
	case "run_command":
		return Metadata{UserFacingName: "run command", Destructive: true, RequiresApproval: true}
	case "git_add":
		return Metadata{UserFacingName: "stage git changes", Destructive: true, RequiresApproval: true}
	case "git_commit":
		return Metadata{UserFacingName: "create git commit", Destructive: true, RequiresApproval: true}
	case "ask_user_choice":
		return Metadata{UserFacingName: "ask user choice"}
	case "ask_user_input":
		return Metadata{UserFacingName: "ask user input"}
	default:
		return Metadata{UserFacingName: name}
	}
}

func mergeMetadata(base, override Metadata) Metadata {
	merged := base
	if strings.TrimSpace(override.UserFacingName) != "" {
		merged.UserFacingName = strings.TrimSpace(override.UserFacingName)
	}
	if override.ReadOnly {
		merged.ReadOnly = true
	}
	if override.Destructive {
		merged.Destructive = true
	}
	if override.ConcurrencySafe {
		merged.ConcurrencySafe = true
	}
	if override.RequiresApproval {
		merged.RequiresApproval = true
	}
	return merged
}

func normalizeMetadata(name string, metadata Metadata) Metadata {
	metadata.UserFacingName = strings.TrimSpace(metadata.UserFacingName)
	if metadata.UserFacingName == "" {
		metadata.UserFacingName = strings.TrimSpace(name)
	}
	if metadata.Destructive {
		metadata.ReadOnly = false
	}
	return metadata
}

func normalizePermissionDecision(decision PermissionDecision) PermissionDecision {
	switch decision.Outcome {
	case PermissionAllow, PermissionAsk, PermissionDeny:
	default:
		decision.Outcome = PermissionPassthrough
	}
	decision.Level = strings.TrimSpace(strings.ToLower(decision.Level))
	decision.Code = strings.TrimSpace(decision.Code)
	if len(decision.Paths) > 0 {
		seen := make(map[string]struct{}, len(decision.Paths))
		filtered := make([]string, 0, len(decision.Paths))
		for _, current := range decision.Paths {
			trimmed := strings.TrimSpace(current)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; ok {
				continue
			}
			seen[trimmed] = struct{}{}
			filtered = append(filtered, trimmed)
		}
		decision.Paths = filtered
	}
	return decision
}
