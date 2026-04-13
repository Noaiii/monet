package tools

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
)

// Sensitive path checks stay intentionally conservative: protect internal
// control directories by default, and require an extra confirmation before the
// model reads or stages files that commonly contain secrets.
func newReadFilePermissionChecker(root string) PermissionCheckerFunc {
	return func(_ context.Context, args json.RawMessage) (PermissionDecision, error) {
		var input struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		_, rel, err := resolvePath(root, input.Path)
		if err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		return classifySensitivePaths([]string{rel}), nil
	}
}

func newApplyPatchPermissionChecker() PermissionCheckerFunc {
	return func(_ context.Context, args json.RawMessage) (PermissionDecision, error) {
		normalized, err := NormalizeApplyPatchArgs(args)
		if err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		input, err := decodeApplyPatchArgs(normalized)
		if err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		if decision := classifySensitivePaths(collectPatchPaths(input.Patch)); decision.Outcome != PermissionPassthrough {
			return decision, nil
		}
		if patchContainsSensitiveContent(input.Patch) {
			return PermissionDecision{
				Outcome:     PermissionAsk,
				Level:       "high",
				Code:        PermissionCodeSensitiveContent,
				RememberKey: "permission:sensitive_content",
			}, nil
		}
		return PermissionDecision{Outcome: PermissionPassthrough}, nil
	}
}

func newGitAddPermissionChecker(root string) PermissionCheckerFunc {
	return func(_ context.Context, args json.RawMessage) (PermissionDecision, error) {
		var input struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		paths, err := gitScopePaths(root, input.Paths)
		if err != nil {
			return PermissionDecision{Outcome: PermissionPassthrough}, nil
		}
		return classifySensitivePaths(paths), nil
	}
}

func classifySensitivePaths(paths []string) PermissionDecision {
	protected := make([]string, 0, len(paths))
	sensitive := make([]string, 0, len(paths))
	for _, current := range paths {
		normalized := normalizePermissionPath(current)
		if normalized == "" {
			continue
		}
		switch {
		case isProtectedControlPath(normalized):
			protected = append(protected, normalized)
		case isSensitiveSecretPath(normalized):
			sensitive = append(sensitive, normalized)
		}
	}
	if len(protected) > 0 {
		return PermissionDecision{
			Outcome:     PermissionDeny,
			Level:       "high",
			Code:        PermissionCodeProtectedPath,
			Paths:       protected,
			RememberKey: "permission:protected_path:" + strings.Join(protected, ","),
		}
	}
	if len(sensitive) > 0 {
		return PermissionDecision{
			Outcome:     PermissionAsk,
			Level:       "high",
			Code:        PermissionCodeSensitivePath,
			Paths:       sensitive,
			RememberKey: "permission:sensitive_path:" + strings.Join(sensitive, ","),
		}
	}
	return PermissionDecision{Outcome: PermissionPassthrough}
}

func normalizePermissionPath(rel string) string {
	normalized := filepath.ToSlash(strings.TrimSpace(rel))
	normalized = strings.TrimPrefix(normalized, "./")
	if normalized == "" {
		return "."
	}
	return normalized
}

func isProtectedControlPath(rel string) bool {
	lower := strings.ToLower(normalizePermissionPath(rel))
	return lower == ".git" ||
		strings.HasPrefix(lower, ".git/") ||
		lower == ".monet" ||
		strings.HasPrefix(lower, ".monet/")
}

func isSensitiveSecretPath(rel string) bool {
	lower := strings.ToLower(normalizePermissionPath(rel))
	base := path.Base(lower)

	switch base {
	case ".env":
		return true
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	}

	if strings.HasPrefix(base, ".env.") {
		switch base {
		case ".env.example", ".env.sample", ".env.template", ".env.dist":
			return false
		default:
			return true
		}
	}

	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".crt", ".cer"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return false
}

func collectPatchPaths(patch string) []string {
	paths := make([]string, 0, 4)
	lines := strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n")
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "*** Add File: "):
			paths = append(paths, strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: ")))
		case strings.HasPrefix(line, "*** Update File: "):
			paths = append(paths, strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: ")))
		case strings.HasPrefix(line, "*** Delete File: "):
			paths = append(paths, strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: ")))
		case strings.HasPrefix(line, "*** Move to: "):
			paths = append(paths, strings.TrimSpace(strings.TrimPrefix(line, "*** Move to: ")))
		}
	}
	return paths
}

func patchContainsSensitiveContent(patch string) bool {
	lines := strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++") {
			continue
		}
		lower := strings.ToLower(line[1:])
		switch {
		case strings.Contains(lower, "private key-----"):
			return true
		case strings.Contains(lower, "openai_api_key="):
			return true
		case strings.Contains(lower, "anthropic_api_key="):
			return true
		case strings.Contains(lower, "aws_secret_access_key="):
			return true
		}
	}
	return false
}
