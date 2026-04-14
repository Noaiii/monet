package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"monet/internal/llm"
)

type applyPatchTool struct {
	root string
}

type patchDocument struct {
	Actions []patchAction
}

type patchAction struct {
	Kind           string
	Path           string
	MoveTo         string
	Hunks          []patchHunk
	AddLines       []string
	NoNewlineAtEnd bool
}

type patchHunk struct {
	Lines []patchLine
}

type patchLine struct {
	Kind byte
	Text string
}

func NewApplyPatchTool(root string) Tool {
	return WithSpec(&applyPatchTool{root: root}, Spec{
		Checker: newApplyPatchPermissionChecker(),
	})
}

func (t *applyPatchTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "apply_patch",
		Description: "Apply a text patch for creating, updating, moving, or deleting files. Tool args must be valid JSON with a patch string. In Add File sections, every file-content line should start with +, including blank lines.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"patch": map[string]any{
					"type":        "string",
					"description": "Patch text in this format: *** Begin Patch, then one or more Add File / Update File / Delete File sections, then *** End Patch. Add File content lines must start with +. Update hunks use @@ followed by lines prefixed with space, +, or -.",
				},
			},
			"required": []string{"patch"},
		},
	}
}

func (t *applyPatchTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	normalized, err := t.NormalizeArgs(args)
	if err != nil {
		return "", err
	}

	input, err := decodeApplyPatchArgs(normalized)
	if err != nil {
		return "", err
	}

	doc, err := parsePatch(input.Patch)
	if err != nil {
		return "", err
	}

	var summaries []string
	for _, action := range doc.Actions {
		summary, err := t.applyAction(action)
		if err != nil {
			return strings.Join(summaries, "\n"), err
		}
		summaries = append(summaries, summary)
	}

	return strings.Join(summaries, "\n"), nil
}

func (t *applyPatchTool) ValidateArgs(args json.RawMessage) error {
	_, err := t.NormalizeArgs(args)
	return err
}

func (t *applyPatchTool) NormalizeArgs(args json.RawMessage) (json.RawMessage, error) {
	return normalizeApplyPatchArgs(args)
}

// NormalizeApplyPatchArgs repairs common provider formatting drift so approval
// and execution can reason over the same canonical patch document.
func NormalizeApplyPatchArgs(args json.RawMessage) (json.RawMessage, error) {
	return normalizeApplyPatchArgs(args)
}

func normalizeApplyPatchArgs(args json.RawMessage) (json.RawMessage, error) {
	input, err := decodeApplyPatchArgs(args)
	if err != nil {
		recovered, ok := recoverApplyPatchArgs(args)
		if !ok {
			return nil, err
		}
		input = recovered
	}
	input.Patch = normalizePatchDocument(input.Patch)

	normalized, marshalErr := json.Marshal(input)
	if marshalErr != nil {
		return nil, fmt.Errorf("normalize args: %w", marshalErr)
	}
	return json.RawMessage(normalized), nil
}

func decodeApplyPatchArgs(args json.RawMessage) (struct {
	Patch string `json:"patch"`
}, error) {
	var input struct {
		Patch string `json:"patch"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return input, fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Patch) == "" {
		return input, fmt.Errorf("patch is required")
	}
	return input, nil
}

func recoverApplyPatchArgs(args json.RawMessage) (struct {
	Patch string `json:"patch"`
}, bool) {
	var input struct {
		Patch string `json:"patch"`
	}
	raw := strings.TrimSpace(string(args))
	if raw == "" {
		return input, false
	}

	if patch, ok := recoverPatchDocument(raw); ok {
		input.Patch = patch
		return input, true
	}

	var patch string
	if err := json.Unmarshal(args, &patch); err == nil {
		if recovered, ok := recoverPatchDocument(patch); ok {
			input.Patch = recovered
			return input, true
		}
	}
	return input, false
}

func recoverPatchDocument(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}

	begin, _ := findPatchMarker(raw, []string{"*** Begin Patch", "Begin Patch"})
	if begin < 0 {
		return "", false
	}
	raw = raw[begin:]

	end, endMarker := findLastPatchMarker(raw, []string{"*** End Patch", "End Patch"})
	if end < 0 {
		return "", false
	}

	patch := normalizePatchDocument(strings.TrimSpace(raw[:end+len(endMarker)]))
	trailing := strings.TrimSpace(raw[end+len(endMarker):])
	if trailing != "" {
		patch = appendTrailingAddFileContent(patch, trailing)
	}
	return patch, true
}

func findPatchMarker(raw string, markers []string) (int, string) {
	bestIndex := -1
	bestMarker := ""
	for _, marker := range markers {
		index := strings.Index(raw, marker)
		if index < 0 {
			continue
		}
		if bestIndex == -1 || index < bestIndex {
			bestIndex = index
			bestMarker = marker
		}
	}
	return bestIndex, bestMarker
}

func findLastPatchMarker(raw string, markers []string) (int, string) {
	bestIndex := -1
	bestMarker := ""
	for _, marker := range markers {
		index := strings.LastIndex(raw, marker)
		if index > bestIndex {
			bestIndex = index
			bestMarker = marker
		}
	}
	return bestIndex, bestMarker
}

type patchControlKind int

const (
	patchControlUnknown patchControlKind = iota
	patchControlBegin
	patchControlEnd
	patchControlAdd
	patchControlDelete
	patchControlUpdate
	patchControlMove
	patchControlEndOfFile
)

// normalizePatchDocument canonicalizes common near-miss patch headers without
// widening the parser itself. Content lines are preserved verbatim.
func normalizePatchDocument(raw string) string {
	lines := splitPatchLines(raw)
	if len(lines) == 0 {
		return strings.TrimSpace(raw)
	}

	normalized := make([]string, 0, len(lines)+1)
	seenBegin := false
	seenEnd := false
	currentAction := ""
	currentActionHasBody := false

	appendBegin := func() {
		if seenBegin {
			return
		}
		normalized = append(normalized, "*** Begin Patch")
		seenBegin = true
	}

	appendContent := func(line string) {
		normalized = append(normalized, line)
		if currentAction != "" {
			currentActionHasBody = true
		}
	}

	for _, line := range lines {
		canonical, kind, ok := canonicalizePatchControlLine(line)
		if !ok {
			appendContent(line)
			continue
		}

		switch kind {
		case patchControlBegin:
			if !seenBegin {
				appendBegin()
				continue
			}
			if !currentActionHasBody {
				continue
			}
			appendContent(line)
		case patchControlEnd:
			appendBegin()
			if seenEnd {
				continue
			}
			normalized = append(normalized, canonical)
			seenEnd = true
			currentAction = ""
			currentActionHasBody = false
		case patchControlAdd, patchControlDelete, patchControlUpdate:
			appendBegin()
			if currentAction == canonical && !currentActionHasBody {
				continue
			}
			normalized = append(normalized, canonical)
			currentAction = canonical
			currentActionHasBody = false
		case patchControlMove:
			if strings.HasPrefix(currentAction, "*** Update File: ") && !currentActionHasBody {
				if len(normalized) > 0 && normalized[len(normalized)-1] == canonical {
					continue
				}
				normalized = append(normalized, canonical)
				continue
			}
			appendContent(line)
		case patchControlEndOfFile:
			if strings.HasPrefix(currentAction, "*** Update File: ") {
				normalized = append(normalized, canonical)
				currentActionHasBody = true
				continue
			}
			appendContent(line)
		default:
			appendContent(line)
		}
	}

	return strings.Join(normalized, "\n")
}

func canonicalizePatchControlLine(line string) (string, patchControlKind, bool) {
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "*** Begin Patch" || trimmed == "Begin Patch":
		return "*** Begin Patch", patchControlBegin, true
	case trimmed == "*** End Patch" || trimmed == "End Patch":
		return "*** End Patch", patchControlEnd, true
	case trimmed == "*** End of File" || trimmed == "End of File":
		return "*** End of File", patchControlEndOfFile, true
	case strings.HasPrefix(trimmed, "*** Add File: "):
		return trimmed, patchControlAdd, true
	case strings.HasPrefix(trimmed, "Add File: "):
		return "*** " + trimmed, patchControlAdd, true
	case strings.HasPrefix(trimmed, "*** Delete File: "):
		return trimmed, patchControlDelete, true
	case strings.HasPrefix(trimmed, "Delete File: "):
		return "*** " + trimmed, patchControlDelete, true
	case strings.HasPrefix(trimmed, "*** Update File: "):
		return trimmed, patchControlUpdate, true
	case strings.HasPrefix(trimmed, "Update File: "):
		return "*** " + trimmed, patchControlUpdate, true
	case strings.HasPrefix(trimmed, "*** Move to: "):
		return trimmed, patchControlMove, true
	case strings.HasPrefix(trimmed, "Move to: "):
		return "*** " + trimmed, patchControlMove, true
	default:
		return "", patchControlUnknown, false
	}
}

// Some providers occasionally return an Add File patch with the actual file
// body emitted after *** End Patch. When the last action is an empty Add File,
// fold that trailing content back into the file body so the patch stays usable.
func appendTrailingAddFileContent(patch, trailing string) string {
	lines := splitPatchLines(patch)
	if len(lines) < 3 || strings.TrimSpace(trailing) == "" {
		return patch
	}
	endIndex := len(lines) - 1
	if lines[endIndex] != "*** End Patch" {
		return patch
	}
	lastAction := lines[endIndex-1]
	if !strings.HasPrefix(lastAction, "*** Add File: ") {
		return patch
	}

	trailingLines := splitPatchLines(trailing)
	withContent := append([]string(nil), lines[:endIndex]...)
	for _, line := range trailingLines {
		withContent = append(withContent, "+"+line)
	}
	withContent = append(withContent, lines[endIndex])
	return strings.Join(withContent, "\n")
}

func (t *applyPatchTool) applyAction(action patchAction) (string, error) {
	switch action.Kind {
	case "add":
		return t.applyAdd(action)
	case "delete":
		return t.applyDelete(action)
	case "update":
		return t.applyUpdate(action)
	default:
		return "", fmt.Errorf("unsupported patch action %q", action.Kind)
	}
}

func (t *applyPatchTool) applyAdd(action patchAction) (string, error) {
	targetAbs, targetRel, err := resolvePath(t.root, action.Path)
	if err != nil {
		return "", err
	}

	if info, err := os.Stat(targetAbs); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("%s already exists as a directory", targetRel)
		}
		return "", fmt.Errorf("%s already exists", targetRel)
	} else if !os.IsNotExist(err) {
		return "", err
	}

	content := strings.Join(action.AddLines, "\n") + "\n"
	if err := writeTextFile(targetAbs, content); err != nil {
		return "", err
	}

	return fmt.Sprintf("added %s", targetRel), nil
}

func (t *applyPatchTool) applyDelete(action patchAction) (string, error) {
	targetAbs, targetRel, err := resolvePath(t.root, action.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(targetAbs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", targetRel)
	}

	if err := os.Remove(targetAbs); err != nil {
		return "", err
	}
	return fmt.Sprintf("deleted %s", targetRel), nil
}

func (t *applyPatchTool) applyUpdate(action patchAction) (string, error) {
	sourceAbs, sourceRel, err := resolvePath(t.root, action.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(sourceAbs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", sourceRel)
	}

	raw, err := os.ReadFile(sourceAbs)
	if err != nil {
		return "", err
	}
	if isBinary(raw) {
		return "", fmt.Errorf("%s appears to be binary", sourceRel)
	}

	eol := detectLineEnding(string(raw))
	originalLines, hadTrailingNewline := splitDocument(string(raw))

	updatedLines, err := applyHunks(originalLines, action.Hunks)
	if err != nil {
		return "", fmt.Errorf("%s: %w", sourceRel, err)
	}

	trailingNewline := hadTrailingNewline
	if action.NoNewlineAtEnd {
		trailingNewline = false
	}
	content := joinDocument(updatedLines, eol, trailingNewline)

	destinationAbs := sourceAbs
	destinationRel := sourceRel
	if action.MoveTo != "" {
		destinationAbs, destinationRel, err = resolvePath(t.root, action.MoveTo)
		if err != nil {
			return "", err
		}
		if destinationAbs != sourceAbs {
			if info, err := os.Stat(destinationAbs); err == nil {
				if info.IsDir() {
					return "", fmt.Errorf("%s already exists as a directory", destinationRel)
				}
				return "", fmt.Errorf("%s already exists", destinationRel)
			} else if !os.IsNotExist(err) {
				return "", err
			}
		}
	}

	if err := writeTextFile(destinationAbs, content); err != nil {
		return "", err
	}
	if destinationAbs != sourceAbs {
		if err := os.Remove(sourceAbs); err != nil {
			return "", err
		}
		return fmt.Sprintf("updated %s and moved to %s", sourceRel, destinationRel), nil
	}

	return fmt.Sprintf("updated %s", sourceRel), nil
}

func parsePatch(raw string) (patchDocument, error) {
	lines := splitPatchLines(raw)
	if len(lines) == 0 {
		return patchDocument{}, fmt.Errorf("patch is empty")
	}
	if lines[0] != "*** Begin Patch" {
		return patchDocument{}, fmt.Errorf("patch must start with *** Begin Patch")
	}

	var doc patchDocument
	var ended bool

	for i := 1; i < len(lines); {
		line := lines[i]
		switch {
		case line == "*** End Patch":
			ended = true
			i++
			if i != len(lines) {
				return patchDocument{}, fmt.Errorf("unexpected content after *** End Patch")
			}
		case strings.HasPrefix(line, "*** Add File: "):
			action, next, err := parseAddFile(lines, i)
			if err != nil {
				return patchDocument{}, err
			}
			doc.Actions = append(doc.Actions, action)
			i = next
		case strings.HasPrefix(line, "*** Delete File: "):
			action, next, err := parseDeleteFile(lines, i)
			if err != nil {
				return patchDocument{}, err
			}
			doc.Actions = append(doc.Actions, action)
			i = next
		case strings.HasPrefix(line, "*** Update File: "):
			action, next, err := parseUpdateFile(lines, i)
			if err != nil {
				return patchDocument{}, err
			}
			doc.Actions = append(doc.Actions, action)
			i = next
		default:
			return patchDocument{}, fmt.Errorf("unexpected patch line: %q", line)
		}
	}

	if !ended {
		return patchDocument{}, fmt.Errorf("patch is missing *** End Patch")
	}
	if len(doc.Actions) == 0 {
		return patchDocument{}, fmt.Errorf("patch does not contain any actions")
	}
	return doc, nil
}

func parseAddFile(lines []string, start int) (patchAction, int, error) {
	path := strings.TrimSpace(strings.TrimPrefix(lines[start], "*** Add File: "))
	if path == "" {
		return patchAction{}, 0, fmt.Errorf("missing path in Add File action")
	}

	action := patchAction{Kind: "add", Path: path}
	i := start + 1
	for i < len(lines) && !isPatchHeader(lines[i]) {
		line := lines[i]
		if strings.HasPrefix(line, "+") {
			line = line[1:]
		}
		action.AddLines = append(action.AddLines, line)
		i++
	}

	if len(action.AddLines) == 0 {
		return patchAction{}, 0, fmt.Errorf("add file %s has no content", path)
	}
	return action, i, nil
}

func parseDeleteFile(lines []string, start int) (patchAction, int, error) {
	path := strings.TrimSpace(strings.TrimPrefix(lines[start], "*** Delete File: "))
	if path == "" {
		return patchAction{}, 0, fmt.Errorf("missing path in Delete File action")
	}
	return patchAction{Kind: "delete", Path: path}, start + 1, nil
}

func parseUpdateFile(lines []string, start int) (patchAction, int, error) {
	path := strings.TrimSpace(strings.TrimPrefix(lines[start], "*** Update File: "))
	if path == "" {
		return patchAction{}, 0, fmt.Errorf("missing path in Update File action")
	}

	action := patchAction{Kind: "update", Path: path}
	i := start + 1

	if i < len(lines) && strings.HasPrefix(lines[i], "*** Move to: ") {
		action.MoveTo = strings.TrimSpace(strings.TrimPrefix(lines[i], "*** Move to: "))
		if action.MoveTo == "" {
			return patchAction{}, 0, fmt.Errorf("missing move destination for update file %s", path)
		}
		i++
	}

	for i < len(lines) && !isPatchActionBoundary(lines[i]) {
		if strings.HasPrefix(lines[i], "@@") {
			hunk, next, err := parseHunk(lines, i)
			if err != nil {
				return patchAction{}, 0, err
			}
			action.Hunks = append(action.Hunks, hunk)
			i = next
			continue
		}
		if lines[i] == "*** End of File" {
			action.NoNewlineAtEnd = true
			i++
			continue
		}
		return patchAction{}, 0, fmt.Errorf("unexpected update line in %s: %q", path, lines[i])
	}

	if len(action.Hunks) == 0 && action.MoveTo == "" {
		return patchAction{}, 0, fmt.Errorf("update file %s has no hunks", path)
	}
	return action, i, nil
}

func parseHunk(lines []string, start int) (patchHunk, int, error) {
	hunk := patchHunk{}
	i := start + 1

	for i < len(lines) && !strings.HasPrefix(lines[i], "@@") && !isPatchActionBoundary(lines[i]) {
		if lines[i] == "*** End of File" {
			break
		}
		if lines[i] == "" {
			return patchHunk{}, 0, fmt.Errorf("empty hunk line at patch line %d", i+1)
		}

		prefix := lines[i][0]
		switch prefix {
		case ' ', '+', '-':
			hunk.Lines = append(hunk.Lines, patchLine{
				Kind: prefix,
				Text: lines[i][1:],
			})
		default:
			return patchHunk{}, 0, fmt.Errorf("invalid hunk line %q", lines[i])
		}
		i++
	}

	if len(hunk.Lines) == 0 {
		return patchHunk{}, 0, fmt.Errorf("empty hunk at patch line %d", start+1)
	}
	return hunk, i, nil
}

func applyHunks(original []string, hunks []patchHunk) ([]string, error) {
	if len(hunks) == 0 {
		out := make([]string, len(original))
		copy(out, original)
		return out, nil
	}

	cursor := 0
	var out []string

	for _, hunk := range hunks {
		oldBlock, newBlock := blocksFromHunk(hunk)
		if len(oldBlock) == 0 {
			return nil, fmt.Errorf("each hunk must contain at least one context or removal line")
		}

		match, err := findUniqueMatch(original, oldBlock, cursor)
		if err != nil {
			return nil, err
		}

		// Some model-generated patches collapse whitespace-only context lines to a
		// plain blank line. Match those hunks locally, but preserve the original
		// file bytes for context lines so near-correct patches do not churn
		// unrelated whitespace.
		matchedBlock := original[match : match+len(oldBlock)]
		newBlock = buildReplacementBlock(hunk, matchedBlock)

		out = append(out, original[cursor:match]...)
		out = append(out, newBlock...)
		cursor = match + len(oldBlock)
	}

	out = append(out, original[cursor:]...)
	return out, nil
}

func blocksFromHunk(hunk patchHunk) ([]string, []string) {
	var oldBlock []string
	var newBlock []string

	for _, line := range hunk.Lines {
		switch line.Kind {
		case ' ':
			oldBlock = append(oldBlock, line.Text)
			newBlock = append(newBlock, line.Text)
		case '-':
			oldBlock = append(oldBlock, line.Text)
		case '+':
			newBlock = append(newBlock, line.Text)
		}
	}

	return oldBlock, newBlock
}

func buildReplacementBlock(hunk patchHunk, matchedOldBlock []string) []string {
	var newBlock []string
	oldIndex := 0

	for _, line := range hunk.Lines {
		switch line.Kind {
		case ' ':
			if oldIndex < len(matchedOldBlock) {
				newBlock = append(newBlock, preserveContextLine(line.Text, matchedOldBlock[oldIndex]))
			} else {
				newBlock = append(newBlock, line.Text)
			}
			oldIndex++
		case '-':
			oldIndex++
		case '+':
			newBlock = append(newBlock, line.Text)
		}
	}

	return newBlock
}

func preserveContextLine(patchLine, originalLine string) string {
	if linesMatchForHunk(patchLine, originalLine) {
		return originalLine
	}
	return patchLine
}

func findUniqueMatch(lines, block []string, cursor int) (int, error) {
	matches := findAllMatches(lines, block)
	if len(matches) == 0 {
		return 0, fmt.Errorf("hunk context was not found")
	}

	var afterCursor []int
	for _, idx := range matches {
		if idx >= cursor {
			afterCursor = append(afterCursor, idx)
		}
	}

	switch {
	case len(afterCursor) == 1:
		return afterCursor[0], nil
	case len(afterCursor) > 1:
		return 0, fmt.Errorf("hunk context is ambiguous after line %d", cursor+1)
	case len(matches) == 1:
		return matches[0], nil
	default:
		return 0, fmt.Errorf("hunk context is ambiguous")
	}
}

func findAllMatches(lines, block []string) []int {
	if len(block) == 0 || len(block) > len(lines) {
		return nil
	}

	var matches []int
	limit := len(lines) - len(block)
	for i := 0; i <= limit; i++ {
		if equalBlock(lines[i:i+len(block)], block) {
			matches = append(matches, i)
		}
	}
	return matches
}

func equalBlock(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !linesMatchForHunk(a[i], b[i]) {
			return false
		}
	}
	return true
}

func linesMatchForHunk(actual, expected string) bool {
	if actual == expected {
		return true
	}
	return isWhitespaceOnlyLine(actual) && isWhitespaceOnlyLine(expected)
}

func isWhitespaceOnlyLine(line string) bool {
	return strings.TrimSpace(line) == ""
}

func splitPatchLines(raw string) []string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func isPatchHeader(line string) bool {
	return line == "*** End Patch" ||
		strings.HasPrefix(line, "*** Add File: ") ||
		strings.HasPrefix(line, "*** Delete File: ") ||
		strings.HasPrefix(line, "*** Update File: ")
}

func isPatchActionBoundary(line string) bool {
	return isPatchHeader(line)
}

func detectLineEnding(content string) string {
	if strings.Contains(content, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func splitDocument(content string) ([]string, bool) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	hadTrailingNewline := strings.HasSuffix(normalized, "\n")
	lines := strings.Split(normalized, "\n")
	if hadTrailingNewline && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 1 && lines[0] == "" && !hadTrailingNewline {
		return nil, false
	}
	return lines, hadTrailingNewline
}

func joinDocument(lines []string, eol string, trailingNewline bool) string {
	if len(lines) == 0 {
		return ""
	}

	content := strings.Join(lines, eol)
	if trailingNewline {
		content += eol
	}
	return content
}

func writeTextFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	tempFile, err := os.CreateTemp(filepath.Dir(path), ".monet-*")
	if err != nil {
		return err
	}

	tempName := tempFile.Name()
	defer os.Remove(tempName)

	if _, err := tempFile.WriteString(content); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}

	return os.Rename(tempName, path)
}
