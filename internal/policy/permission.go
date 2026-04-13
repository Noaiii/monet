package policy

import (
	"strings"

	"monet/internal/i18n"
	"monet/internal/tools"
)

func DescribePermission(messages i18n.Messages, decision tools.PermissionDecision) (reason string, summary string) {
	switch decision.Code {
	case tools.PermissionCodeProtectedPath:
		reason = messages.PermissionReasonProtectedPath()
	case tools.PermissionCodeSensitivePath:
		reason = messages.PermissionReasonSensitivePath()
	case tools.PermissionCodeSensitiveContent:
		reason = messages.PermissionReasonSensitiveContent()
	}

	if len(decision.Paths) > 0 {
		summary = messages.ApprovalPaths(strings.Join(decision.Paths, ", "))
	}
	return strings.TrimSpace(reason), strings.TrimSpace(summary)
}

func maxRiskLevel(left, right string) string {
	if riskRank(right) > riskRank(left) {
		return right
	}
	return left
}

func riskRank(level string) int {
	switch strings.TrimSpace(strings.ToLower(level)) {
	case RiskHigh:
		return 3
	case RiskMedium:
		return 2
	case RiskLow:
		return 1
	default:
		return 0
	}
}
