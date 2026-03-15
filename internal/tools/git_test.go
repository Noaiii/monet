package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitStatusReportsTrackedAndUntrackedChanges(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "app.txt", "hello\n")
	runGitCommand(t, root, "add", "app.txt")
	writeRepoFile(t, root, "app.txt", "hello world\n")
	writeRepoFile(t, root, "notes.txt", "todo\n")

	tool := NewGitStatusTool(root)
	out, err := callTool(t, tool, map[string]any{})
	if err != nil {
		t.Fatalf("git status: %v", err)
	}

	if !strings.Contains(out, "app.txt") {
		t.Fatalf("expected tracked change in status, got: %s", out)
	}
	if !strings.Contains(out, "notes.txt") {
		t.Fatalf("expected untracked file in status, got: %s", out)
	}
}

func TestGitStatusCanRestrictToSubPath(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "a.txt", "one\n")
	writeRepoFile(t, root, "sub/b.txt", "two\n")
	runGitCommand(t, root, "add", "a.txt", "sub/b.txt")
	writeRepoFile(t, root, "a.txt", "one changed\n")
	writeRepoFile(t, root, "sub/b.txt", "two changed\n")

	tool := NewGitStatusTool(root)
	out, err := callTool(t, tool, map[string]any{
		"path": "sub",
	})
	if err != nil {
		t.Fatalf("git status with path: %v", err)
	}

	if !strings.Contains(out, "sub/b.txt") {
		t.Fatalf("expected sub path change, got: %s", out)
	}
	if strings.Contains(out, "a.txt") {
		t.Fatalf("did not expect root file in sub path status, got: %s", out)
	}
}

func TestGitDiffShowsUnstagedChanges(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "app.txt", "old\n")
	runGitCommand(t, root, "add", "app.txt")
	writeRepoFile(t, root, "app.txt", "new\n")

	tool := NewGitDiffTool(root)
	out, err := callTool(t, tool, map[string]any{})
	if err != nil {
		t.Fatalf("git diff: %v", err)
	}

	if !strings.Contains(out, "-old") || !strings.Contains(out, "+new") {
		t.Fatalf("expected diff contents, got: %s", out)
	}
}

func TestGitDiffCachedShowsStagedChanges(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "app.txt", "hello staged\n")
	runGitCommand(t, root, "add", "app.txt")

	tool := NewGitDiffTool(root)
	out, err := callTool(t, tool, map[string]any{
		"cached": true,
	})
	if err != nil {
		t.Fatalf("git diff cached: %v", err)
	}

	if !strings.Contains(out, "app.txt") || !strings.Contains(out, "+hello staged") {
		t.Fatalf("expected staged diff contents, got: %s", out)
	}
}

func TestGitToolsRejectNonRepository(t *testing.T) {
	root := t.TempDir()

	statusTool := NewGitStatusTool(root)
	if _, err := callTool(t, statusTool, map[string]any{}); err == nil {
		t.Fatal("expected non-repo status call to fail")
	}

	diffTool := NewGitDiffTool(root)
	if _, err := callTool(t, diffTool, map[string]any{}); err == nil {
		t.Fatal("expected non-repo diff call to fail")
	}

	addTool := NewGitAddTool(root)
	if _, err := callTool(t, addTool, map[string]any{"paths": []string{"app.txt"}}); err == nil {
		t.Fatal("expected non-repo add call to fail")
	}

	commitTool := NewGitCommitTool(root)
	if _, err := callTool(t, commitTool, map[string]any{"message": "test"}); err == nil {
		t.Fatal("expected non-repo commit call to fail")
	}
}

func TestGitAddStagesPaths(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "app.txt", "hello\n")

	tool := NewGitAddTool(root)
	out, err := callTool(t, tool, map[string]any{
		"paths": []string{"app.txt"},
	})
	if err != nil {
		t.Fatalf("git add: %v", err)
	}

	if !strings.Contains(out, "app.txt") {
		t.Fatalf("expected staged path summary, got: %s", out)
	}

	status := gitOutput(t, root, "status", "--short")
	if !strings.Contains(status, "A  app.txt") {
		t.Fatalf("expected staged file in git status, got: %s", status)
	}
}

func TestGitCommitCreatesCommitFromStagedChanges(t *testing.T) {
	root := initGitRepo(t)
	writeRepoFile(t, root, "app.txt", "hello\n")
	runGitCommand(t, root, "add", "app.txt")

	tool := NewGitCommitTool(root)
	out, err := callTool(t, tool, map[string]any{
		"message": "Add app file",
	})
	if err != nil {
		t.Fatalf("git commit: %v", err)
	}

	if !strings.Contains(out, "message: Add app file") {
		t.Fatalf("expected commit message in output, got: %s", out)
	}

	log := gitOutput(t, root, "log", "--oneline", "-1")
	if !strings.Contains(log, "Add app file") {
		t.Fatalf("expected commit in log, got: %s", log)
	}
}

func TestGitCommitRejectsWithoutStagedChanges(t *testing.T) {
	root := initGitRepo(t)

	tool := NewGitCommitTool(root)
	if _, err := callTool(t, tool, map[string]any{
		"message": "No changes",
	}); err == nil {
		t.Fatal("expected empty commit to fail")
	}
}

func TestGitCommitRejectsWhenWorkspaceIsRepoSubdirectory(t *testing.T) {
	repoRoot := initGitRepo(t)
	subdir := filepath.Join(repoRoot, "sub")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	tool := NewGitCommitTool(subdir)
	if _, err := callTool(t, tool, map[string]any{
		"message": "Should fail",
	}); err == nil {
		t.Fatal("expected subdirectory workspace commit to fail")
	}
}

func TestGitPreparePRSummarizesBranchAgainstMain(t *testing.T) {
	root := initGitRepoOnBranch(t, "main")
	writeRepoFile(t, root, "README.md", "base\n")
	runGitCommand(t, root, "add", "README.md")
	runGitCommand(t, root, "commit", "-m", "Initial commit")

	runGitCommand(t, root, "checkout", "-b", "feature/tank-game")
	writeRepoFile(t, root, "game.html", "<html></html>\n")
	runGitCommand(t, root, "add", "game.html")
	runGitCommand(t, root, "commit", "-m", "Add tank game scaffold")

	tool := NewGitPreparePRTool(root)
	out, err := callTool(t, tool, map[string]any{})
	if err != nil {
		t.Fatalf("git prepare pr: %v", err)
	}

	for _, want := range []string{
		"current_branch: feature/tank-game",
		"base_branch: main",
		"Add tank game scaffold",
		"game.html",
		"branch looks ready for a PR summary",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output: %s", want, out)
		}
	}
}

func TestGitPreparePRWarnsOnPrimaryBranch(t *testing.T) {
	root := initGitRepoOnBranch(t, "main")
	writeRepoFile(t, root, "README.md", "base\n")
	runGitCommand(t, root, "add", "README.md")
	runGitCommand(t, root, "commit", "-m", "Initial commit")
	writeRepoFile(t, root, "README.md", "changed\n")

	tool := NewGitPreparePRTool(root)
	out, err := callTool(t, tool, map[string]any{})
	if err != nil {
		t.Fatalf("git prepare pr: %v", err)
	}
	if !strings.Contains(out, "create a feature branch before preparing a PR") {
		t.Fatalf("expected primary branch recommendation, got: %s", out)
	}
}

func callTool(t *testing.T, tool Tool, input map[string]any) (string, error) {
	t.Helper()

	args, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return tool.Call(context.Background(), args)
}

func initGitRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	runGitCommand(t, root, "init")
	runGitCommand(t, root, "config", "user.name", "Monet Test")
	runGitCommand(t, root, "config", "user.email", "monet@example.com")
	return root
}

func initGitRepoOnBranch(t *testing.T, branch string) string {
	t.Helper()

	root := t.TempDir()
	runGitCommand(t, root, "init", "-b", branch)
	runGitCommand(t, root, "config", "user.name", "Monet Test")
	runGitCommand(t, root, "config", "user.email", "monet@example.com")
	return root
}

func runGitCommand(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}

func writeRepoFile(t *testing.T, root, relPath, content string) {
	t.Helper()

	target := filepath.Join(root, relPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir parent: %v", err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}
