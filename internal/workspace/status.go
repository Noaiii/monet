package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const gitStatusTimeout = 2 * time.Second

type GitStatus struct {
	Available      bool
	Branch         string
	Detached       bool
	Staged         int
	Modified       int
	Untracked      int
	StagedPaths    []string
	ModifiedPaths  []string
	UntrackedPaths []string
}

func (s GitStatus) Dirty() bool {
	return s.Staged > 0 || s.Modified > 0 || s.Untracked > 0
}

func SnapshotGit(root string) (GitStatus, error) {
	if strings.TrimSpace(root) == "" {
		return GitStatus{}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()

	out, err := runGitStatus(ctx, root)
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return GitStatus{}, nil
		}
		return GitStatus{}, err
	}
	return parseGitStatus(out), nil
}

func runGitStatus(ctx context.Context, root string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "status", "--short", "--branch")
	cmd.Dir = root

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("git status failed: %s", message)
	}

	return stdout.String(), nil
}

func parseGitStatus(raw string) GitStatus {
	snapshot := GitStatus{}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for index, line := range lines {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}

		if index == 0 && strings.HasPrefix(line, "## ") {
			snapshot.Available = true
			parseBranchLine(&snapshot, strings.TrimSpace(strings.TrimPrefix(line, "## ")))
			continue
		}

		snapshot.Available = true
		parseFileStatusLine(&snapshot, line)
	}
	return snapshot
}

func parseBranchLine(snapshot *GitStatus, line string) {
	switch {
	case line == "HEAD", strings.HasPrefix(line, "HEAD "), strings.Contains(line, "no branch"):
		snapshot.Detached = true
		snapshot.Branch = "HEAD"
	case strings.HasPrefix(line, "No commits yet on "):
		snapshot.Branch = strings.TrimSpace(strings.TrimPrefix(line, "No commits yet on "))
	default:
		branch := line
		if head, _, ok := strings.Cut(branch, "..."); ok {
			branch = head
		}
		if head, _, ok := strings.Cut(branch, " "); ok {
			branch = head
		}
		snapshot.Branch = strings.TrimSpace(branch)
	}
}

func parseFileStatusLine(snapshot *GitStatus, line string) {
	if len(line) < 2 {
		return
	}

	status := line[:2]
	path := parseGitStatusPath(line)
	switch status {
	case "??":
		snapshot.Untracked++
		snapshot.UntrackedPaths = appendUniquePath(snapshot.UntrackedPaths, path)
		return
	case "!!":
		return
	}

	if status[0] != ' ' {
		snapshot.Staged++
		snapshot.StagedPaths = appendUniquePath(snapshot.StagedPaths, path)
	}
	if status[1] != ' ' {
		snapshot.Modified++
		snapshot.ModifiedPaths = appendUniquePath(snapshot.ModifiedPaths, path)
	}
}

func parseGitStatusPath(line string) string {
	if len(line) <= 3 {
		return ""
	}
	return strings.TrimSpace(line[3:])
}

func appendUniquePath(paths []string, path string) []string {
	path = strings.TrimSpace(path)
	if path == "" {
		return paths
	}
	for _, existing := range paths {
		if existing == path {
			return paths
		}
	}
	return append(paths, path)
}
