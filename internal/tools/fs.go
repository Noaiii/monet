package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"monet/internal/llm"
)

const (
	defaultReadBytes    = 32 * 1024
	maxReadBytes        = 256 * 1024
	maxSearchFileBytes  = 1 * 1024 * 1024
	defaultSearchResult = 50
	maxListEntries      = 300
)

type listFilesTool struct {
	root string
}

func NewListFilesTool(root string) Tool {
	return &listFilesTool{root: root}
}

func (t *listFilesTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "list_files",
		Description: "List files and directories inside the workspace.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Directory to list, relative to the workspace root.",
				},
				"max_depth": map[string]any{
					"type":        "integer",
					"description": "Maximum depth to recurse. Defaults to 3.",
				},
			},
		},
	}
}

func (t *listFilesTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path     string `json:"path"`
		MaxDepth int    `json:"max_depth"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	maxDepth := input.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 3
	}

	targetAbs, targetRel, err := resolvePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(targetAbs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", targetRel)
	}

	var lines []string
	baseDepth := pathDepth(targetAbs)

	err = filepath.WalkDir(targetAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if path != targetAbs && d.IsDir() && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}

		depth := pathDepth(path) - baseDepth
		if depth > maxDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if path == targetAbs {
			lines = append(lines, displayDir(targetRel))
			return nil
		}

		_, rel, err := resolvePath(t.root, path)
		if err != nil {
			return err
		}

		entry := rel
		if d.IsDir() {
			entry = displayDir(entry)
		}
		lines = append(lines, entry)

		if len(lines) >= maxListEntries {
			return fmt.Errorf("too many entries, stop listing after %d", maxListEntries)
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	return strings.Join(lines, "\n"), nil
}

type readFileTool struct {
	root string
}

func NewReadFileTool(root string) Tool {
	return WithSpec(&readFileTool{root: root}, Spec{
		Checker: newReadFilePermissionChecker(root),
	})
}

func (t *readFileTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "read_file",
		Description: "Read a text file inside the workspace.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "File path relative to the workspace root.",
				},
				"start_line": map[string]any{
					"type":        "integer",
					"description": "Optional 1-based inclusive start line.",
				},
				"end_line": map[string]any{
					"type":        "integer",
					"description": "Optional 1-based inclusive end line.",
				},
				"max_bytes": map[string]any{
					"type":        "integer",
					"description": "Maximum bytes to read when no line range is provided. Defaults to 32768.",
				},
			},
			"required": []string{"path"},
		},
	}
}

func (t *readFileTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
		MaxBytes  int    `json:"max_bytes"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	targetAbs, targetRel, err := resolvePath(t.root, input.Path)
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

	if input.StartLine > 0 || input.EndLine > 0 {
		if info.Size() > maxSearchFileBytes {
			return "", fmt.Errorf("%s is too large for line-based reads", targetRel)
		}

		content, err := os.ReadFile(targetAbs)
		if err != nil {
			return "", err
		}
		if isBinary(content) {
			return "", fmt.Errorf("%s appears to be binary", targetRel)
		}

		lines := splitLines(string(content))
		start, end, err := normalizeLineRange(input.StartLine, input.EndLine, len(lines))
		if err != nil {
			return "", err
		}
		return formatLineSlice(targetRel, lines, start, end), nil
	}

	maxBytes := input.MaxBytes
	if maxBytes <= 0 || maxBytes > maxReadBytes {
		maxBytes = defaultReadBytes
	}

	file, err := os.Open(targetAbs)
	if err != nil {
		return "", err
	}
	defer file.Close()

	content, err := io.ReadAll(io.LimitReader(file, int64(maxBytes+1)))
	if err != nil {
		return "", err
	}
	truncated := len(content) > maxBytes
	if truncated {
		content = content[:maxBytes]
	}
	if isBinary(content) {
		return "", fmt.Errorf("%s appears to be binary", targetRel)
	}

	text := string(content)
	if truncated {
		text += "\n\n[truncated]"
	}
	return text, nil
}

type searchTextTool struct {
	root string
}

func NewSearchTextTool(root string) Tool {
	return &searchTextTool{root: root}
}

func (t *searchTextTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "search_text",
		Description: "Search for a text snippet across files in the workspace.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Text to search for.",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Optional directory or file path to limit the search.",
				},
				"max_results": map[string]any{
					"type":        "integer",
					"description": "Maximum matches to return. Defaults to 50.",
				},
			},
			"required": []string{"query"},
		},
	}
}

func (t *searchTextTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Query      string `json:"query"`
		Path       string `json:"path"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if strings.TrimSpace(input.Query) == "" {
		return "", fmt.Errorf("query is required")
	}

	maxResults := input.MaxResults
	if maxResults <= 0 {
		maxResults = defaultSearchResult
	}

	targetAbs, _, err := resolvePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	var matches []string
	walkErr := filepath.WalkDir(targetAbs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if path != targetAbs && shouldSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxSearchFileBytes {
			return nil
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()

		sample := make([]byte, 8000)
		n, _ := file.Read(sample)
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if isBinary(sample[:n]) {
			return nil
		}

		scanner := bufio.NewScanner(file)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, maxSearchFileBytes)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			if strings.Contains(line, input.Query) {
				_, rel, err := resolvePath(t.root, path)
				if err != nil {
					return err
				}
				matches = append(matches, fmt.Sprintf("%s:%d:%s", rel, lineNo, line))
				if len(matches) >= maxResults {
					return stopWalk{reason: "reached max results"}
				}
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
		return nil
	})
	if err := ignoreStopWalk(walkErr); err != nil {
		return "", err
	}

	if len(matches) == 0 {
		return "no matches", nil
	}
	return strings.Join(matches, "\n"), nil
}

type writeFileTool struct {
	root string
}

func NewWriteFileTool(root string) Tool {
	return &writeFileTool{root: root}
}

func (t *writeFileTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "write_file",
		Description: "Write a full text file inside the workspace, creating parent directories if needed.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "File path relative to the workspace root.",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "Full file contents to write.",
				},
			},
			"required": []string{"path", "content"},
		},
	}
}

func (t *writeFileTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}

	targetAbs, targetRel, err := resolvePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(targetAbs, []byte(input.Content), 0o644); err != nil {
		return "", err
	}

	return fmt.Sprintf("wrote %s (%d bytes)", targetRel, len(input.Content)), nil
}

type replaceTextTool struct {
	root string
}

func NewReplaceTextTool(root string) Tool {
	return &replaceTextTool{root: root}
}

func (t *replaceTextTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        "replace_text",
		Description: "Replace a text snippet inside a file.",
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "File path relative to the workspace root.",
				},
				"old": map[string]any{
					"type":        "string",
					"description": "Exact text to replace.",
				},
				"new": map[string]any{
					"type":        "string",
					"description": "Replacement text.",
				},
				"replace_all": map[string]any{
					"type":        "boolean",
					"description": "Replace every occurrence. Defaults to false.",
				},
			},
			"required": []string{"path", "old", "new"},
		},
	}
}

func (t *replaceTextTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Path       string `json:"path"`
		Old        string `json:"old"`
		New        string `json:"new"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", fmt.Errorf("decode args: %w", err)
	}
	if input.Old == "" {
		return "", fmt.Errorf("old text must not be empty")
	}

	targetAbs, targetRel, err := resolvePath(t.root, input.Path)
	if err != nil {
		return "", err
	}

	content, err := os.ReadFile(targetAbs)
	if err != nil {
		return "", err
	}
	if isBinary(content) {
		return "", fmt.Errorf("%s appears to be binary", targetRel)
	}

	raw := string(content)
	count := strings.Count(raw, input.Old)
	if count == 0 {
		return "", fmt.Errorf("text not found in %s", targetRel)
	}
	if !input.ReplaceAll && count != 1 {
		return "", fmt.Errorf("text occurs %d times in %s; set replace_all to true or choose a more specific match", count, targetRel)
	}

	replaced := 1
	out := strings.Replace(raw, input.Old, input.New, 1)
	if input.ReplaceAll {
		replaced = count
		out = strings.ReplaceAll(raw, input.Old, input.New)
	}

	if err := os.WriteFile(targetAbs, []byte(out), 0o644); err != nil {
		return "", err
	}

	return fmt.Sprintf("updated %s (replaced %d occurrence)", targetRel, replaced), nil
}

type stopWalk struct {
	reason string
}

func (e stopWalk) Error() string {
	return e.reason
}

func ignoreStopWalk(err error) error {
	if err == nil {
		return nil
	}
	var stop stopWalk
	if ok := errorAs(err, &stop); ok {
		return nil
	}
	return err
}

func errorAs(err error, target any) bool {
	switch t := target.(type) {
	case *stopWalk:
		stop, ok := err.(stopWalk)
		if !ok {
			return false
		}
		*t = stop
		return true
	default:
		return false
	}
}

func resolvePath(root, input string) (abs string, rel string, err error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace root: %w", err)
	}

	candidate := strings.TrimSpace(input)
	if candidate == "" {
		candidate = "."
	}
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(rootAbs, candidate)
	}

	abs, err = filepath.Abs(candidate)
	if err != nil {
		return "", "", fmt.Errorf("resolve path %q: %w", input, err)
	}

	rel, err = filepath.Rel(rootAbs, abs)
	if err != nil {
		return "", "", fmt.Errorf("compute relative path: %w", err)
	}

	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", "", fmt.Errorf("path %q escapes workspace root", input)
	}

	if rel == "." {
		return abs, ".", nil
	}
	return abs, filepath.ToSlash(rel), nil
}

func shouldSkipDir(name string) bool {
	switch name {
	case ".git", "node_modules", ".next", "dist", "build":
		return true
	default:
		return false
	}
}

func pathDepth(path string) int {
	clean := filepath.Clean(path)
	if clean == string(os.PathSeparator) {
		return 0
	}
	return strings.Count(clean, string(os.PathSeparator))
}

func displayDir(path string) string {
	if path == "." {
		return "./"
	}
	return strings.TrimSuffix(path, "/") + "/"
}

func isBinary(content []byte) bool {
	return bytes.IndexByte(content, 0) >= 0
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func normalizeLineRange(start, end, total int) (int, int, error) {
	if total == 0 {
		return 1, 0, nil
	}
	if start <= 0 {
		start = 1
	}
	if end <= 0 || end > total {
		end = total
	}
	if start > end {
		return 0, 0, fmt.Errorf("invalid line range: start %d after end %d", start, end)
	}
	if start > total {
		return 0, 0, fmt.Errorf("start line %d exceeds file length %d", start, total)
	}
	return start, end, nil
}

func formatLineSlice(path string, lines []string, start, end int) string {
	var out []string
	out = append(out, fmt.Sprintf("# %s:%d-%d", path, start, end))
	for i := start; i <= end; i++ {
		out = append(out, fmt.Sprintf("%d\t%s", i, lines[i-1]))
	}
	return strings.Join(out, "\n")
}
