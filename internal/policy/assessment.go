package policy

import (
	"encoding/json"
	"strings"

	"monet/internal/i18n"
	"monet/internal/tools"
)

const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"

	broadPatchThreshold  = 8
	broadGitAddThreshold = 5
)

type Assessment struct {
	ToolName    string
	Level       string
	Reason      string
	Summary     string
	RememberKey string
}

func Assess(messages i18n.Messages, req Request) Assessment {
	assessment := Assessment{
		ToolName:    req.ToolName,
		Level:       RiskHigh,
		Reason:      messages.ApprovalReasonMalformedRequest(),
		Summary:     summarizeRequest(messages, req),
		RememberKey: req.ToolName,
	}

	switch req.ToolName {
	case "run_command":
		assessment = assessRunCommand(messages, req, assessment)
	case "apply_patch":
		assessment = assessApplyPatch(messages, req, assessment)
	case "git_add":
		assessment = assessGitAdd(messages, req, assessment)
	case "git_commit":
		assessment = assessGitCommit(messages, req, assessment)
	}
	if req.Permission.Outcome == tools.PermissionAsk {
		reason, summary := DescribePermission(messages, req.Permission)
		assessment.Level = maxRiskLevel(assessment.Level, req.Permission.Level)
		if strings.TrimSpace(reason) != "" {
			assessment.Reason = reason
		}
		if strings.TrimSpace(summary) != "" {
			assessment.Summary = joinNonEmptyLines(summary, assessment.Summary)
		}
		if strings.TrimSpace(req.Permission.RememberKey) != "" {
			assessment.RememberKey = req.Permission.RememberKey
		}
	}
	return assessment
}

func assessRunCommand(messages i18n.Messages, req Request, assessment Assessment) Assessment {
	var input struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(req.Args, &input); err != nil || strings.TrimSpace(input.Command) == "" {
		assessment.RememberKey = "run_command:unknown"
		return assessment
	}

	command := normalizeCommand(input.Command)
	// Command approval must stay conservative: low risk is reserved for simple,
	// obviously read-only commands, while everything else is treated as mutating
	// or dangerous to keep the UX trustworthy.
	switch signal := dangerousCommandSignal(command); {
	case signal != "":
		assessment.Level = RiskHigh
		assessment.Reason = messages.ApprovalReasonDangerousCommand(signal)
		assessment.RememberKey = "run_command:dangerous"
	case isReadOnlyCommand(command):
		assessment.Level = RiskLow
		assessment.Reason = messages.ApprovalReasonReadOnlyCommand()
		assessment.RememberKey = "run_command:read_only"
	default:
		assessment.Level = RiskMedium
		assessment.Reason = messages.ApprovalReasonCommandMayChangeWorkspace()
		assessment.RememberKey = "run_command:mutating"
	}

	return assessment
}

func assessApplyPatch(messages i18n.Messages, req Request, assessment Assessment) Assessment {
	input, ok := decodeNormalizedApplyPatchArgs(req.Args)
	if !ok {
		assessment.RememberKey = "apply_patch:unknown"
		return assessment
	}

	stats := collectPatchStats(input.Patch)
	switch {
	case stats.touchedFiles() == 0:
		assessment.Level = RiskHigh
		assessment.Reason = messages.ApprovalReasonMalformedRequest()
		assessment.RememberKey = "apply_patch:unknown"
	case stats.deletes > 0:
		assessment.Level = RiskHigh
		assessment.Reason = messages.ApprovalReasonPatchDeletesFiles(stats.deletes)
		assessment.RememberKey = "apply_patch:delete"
	case stats.touchedFiles() >= broadPatchThreshold:
		assessment.Level = RiskHigh
		assessment.Reason = messages.ApprovalReasonPatchTouchesManyFiles(stats.touchedFiles())
		assessment.RememberKey = "apply_patch:broad"
	default:
		assessment.Level = RiskMedium
		assessment.Reason = messages.ApprovalReasonPatchEditsFiles(stats.touchedFiles())
		assessment.RememberKey = "apply_patch:edit"
	}

	return assessment
}

func assessGitAdd(messages i18n.Messages, req Request, assessment Assessment) Assessment {
	var input struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(req.Args, &input); err != nil {
		assessment.RememberKey = "git_add:unknown"
		return assessment
	}

	count, broad := summarizePaths(input.Paths)
	switch {
	case count == 0:
		assessment.Level = RiskHigh
		assessment.Reason = messages.ApprovalReasonMalformedRequest()
		assessment.RememberKey = "git_add:unknown"
	case broad:
		assessment.Level = RiskMedium
		assessment.Reason = messages.ApprovalReasonGitAddBroad(count)
		assessment.RememberKey = "git_add:broad"
	default:
		assessment.Level = RiskLow
		assessment.Reason = messages.ApprovalReasonGitAddScoped(count)
		assessment.RememberKey = "git_add:scoped"
	}

	return assessment
}

func assessGitCommit(messages i18n.Messages, req Request, assessment Assessment) Assessment {
	var input struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(req.Args, &input); err != nil || strings.TrimSpace(input.Message) == "" {
		assessment.RememberKey = "git_commit:unknown"
		return assessment
	}

	assessment.Level = RiskMedium
	assessment.Reason = messages.ApprovalReasonGitCommit()
	assessment.RememberKey = "git_commit"
	return assessment
}

func summarizeRequest(messages i18n.Messages, req Request) string {
	switch req.ToolName {
	case "run_command":
		var input struct {
			Command string `json:"command"`
			Shell   string `json:"shell"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && strings.TrimSpace(input.Command) != "" {
			command := strings.TrimSpace(input.Command)
			if shell := strings.TrimSpace(input.Shell); shell != "" && !strings.EqualFold(shell, "zsh") {
				command = "[" + shell + "] " + command
			}
			return messages.ApprovalCommand(command)
		}
	case "apply_patch":
		if input, ok := decodeNormalizedApplyPatchArgs(req.Args); ok {
			return messages.ApprovalPatchPreview(previewPatch(input.Patch))
		}
	case "git_add":
		var input struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil {
			var cleaned []string
			for _, path := range input.Paths {
				trimmed := strings.TrimSpace(path)
				if trimmed != "" {
					cleaned = append(cleaned, trimmed)
				}
			}
			if len(cleaned) > 0 {
				return messages.ApprovalPaths(strings.Join(cleaned, ", "))
			}
		}
	case "git_commit":
		var input struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Args, &input); err == nil && strings.TrimSpace(input.Message) != "" {
			return messages.ApprovalCommitMessage(strings.TrimSpace(input.Message))
		}
	}

	raw := strings.TrimSpace(string(req.Args))
	if raw == "" {
		return messages.ApprovalNoArguments()
	}
	if len(raw) > 400 {
		raw = raw[:400] + "\n[truncated]"
	}
	return raw
}

func previewPatch(patch string) string {
	lines := strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n")
	if len(lines) > 12 {
		lines = append(lines[:12], "[truncated]")
	}
	return strings.Join(lines, "\n")
}

func decodeNormalizedApplyPatchArgs(args json.RawMessage) (struct {
	Patch string `json:"patch"`
}, bool) {
	var input struct {
		Patch string `json:"patch"`
	}
	normalized, err := tools.NormalizeApplyPatchArgs(args)
	if err != nil {
		return input, false
	}
	if err := json.Unmarshal(normalized, &input); err != nil || strings.TrimSpace(input.Patch) == "" {
		return input, false
	}
	return input, true
}

func normalizeCommand(command string) string {
	command = strings.TrimSpace(strings.ToLower(command))
	return strings.Join(strings.Fields(command), " ")
}

func dangerousCommandSignal(command string) string {
	padded := " " + command + " "

	switch {
	case strings.Contains(command, "git reset --hard"):
		return "git reset --hard"
	case strings.Contains(command, "git clean -"):
		return "git clean"
	case strings.Contains(command, "| sh"), strings.Contains(command, "| bash"):
		return "pipe-to-shell"
	case strings.Contains(padded, " rm "):
		return "rm"
	case strings.Contains(padded, " sudo "):
		return "sudo"
	case strings.Contains(padded, " chmod "):
		return "chmod"
	case strings.Contains(padded, " chown "):
		return "chown"
	case strings.Contains(padded, " curl "):
		return "curl"
	case strings.Contains(padded, " wget "):
		return "wget"
	case strings.Contains(padded, " ssh "):
		return "ssh"
	case strings.Contains(padded, " scp "):
		return "scp"
	case strings.Contains(padded, " rsync "):
		return "rsync"
	case strings.Contains(padded, " dd "):
		return "dd"
	case strings.Contains(command, "mkfs"):
		return "mkfs"
	case strings.Contains(command, "shutdown"), strings.Contains(command, "reboot"):
		return "shutdown"
	default:
		return ""
	}
}

func isReadOnlyCommand(command string) bool {
	if command == "" || hasShellControlSyntax(command) {
		return false
	}

	for _, prefix := range []string{
		"pwd",
		"ls",
		"cat",
		"head",
		"tail",
		"wc",
		"find",
		"rg",
		"grep",
		"sed -n",
		"git status",
		"git diff",
		"git log",
		"git show",
		"git branch --show-current",
		"go test",
		"go vet",
		"pytest",
		"cargo test",
		"cargo check",
		"npm test",
		"pnpm test",
		"yarn test",
		"echo",
	} {
		if hasCommandPrefix(command, prefix) {
			return true
		}
	}

	return false
}

func hasCommandPrefix(command, prefix string) bool {
	if !strings.HasPrefix(command, prefix) {
		return false
	}
	if len(command) == len(prefix) {
		return true
	}
	return command[len(prefix)] == ' '
}

func hasShellControlSyntax(command string) bool {
	for _, token := range []string{"&&", "||", ";", "|", ">", "<", "$(", "`"} {
		if strings.Contains(command, token) {
			return true
		}
	}
	return false
}

type patchStats struct {
	adds    int
	updates int
	deletes int
	files   map[string]struct{}
}

func collectPatchStats(patch string) patchStats {
	stats := patchStats{files: make(map[string]struct{})}
	for _, line := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "*** Add File: "):
			stats.adds++
			stats.files[strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: "))] = struct{}{}
		case strings.HasPrefix(line, "*** Update File: "):
			stats.updates++
			stats.files[strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: "))] = struct{}{}
		case strings.HasPrefix(line, "*** Delete File: "):
			stats.deletes++
			stats.files[strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: "))] = struct{}{}
		}
	}
	return stats
}

func (s patchStats) touchedFiles() int {
	return len(s.files)
}

func summarizePaths(paths []string) (count int, broad bool) {
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		trimmed := strings.TrimSpace(path)
		if trimmed == "" {
			continue
		}
		if trimmed == "." || trimmed == "./" {
			broad = true
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		count++
	}
	// Remembered approvals are scoped by risk bucket, so staging many files or
	// the whole workspace should not inherit a previous approval for one file.
	if count >= broadGitAddThreshold {
		broad = true
	}
	return count, broad
}
