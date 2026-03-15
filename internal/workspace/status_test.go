package workspace

import "testing"

func TestParseGitStatusCountsBranchAndChanges(t *testing.T) {
	snapshot := parseGitStatus("## main...origin/main [ahead 1]\nM  staged.go\n M modified.go\nMM mixed.go\n?? new.txt\n")

	if !snapshot.Available {
		t.Fatal("expected snapshot to be available")
	}
	if snapshot.Branch != "main" || snapshot.Detached {
		t.Fatalf("unexpected branch state: %+v", snapshot)
	}
	if snapshot.Staged != 2 {
		t.Fatalf("unexpected staged count: %d", snapshot.Staged)
	}
	if snapshot.Modified != 2 {
		t.Fatalf("unexpected modified count: %d", snapshot.Modified)
	}
	if snapshot.Untracked != 1 {
		t.Fatalf("unexpected untracked count: %d", snapshot.Untracked)
	}
}

func TestParseGitStatusHandlesDetachedHead(t *testing.T) {
	snapshot := parseGitStatus("## HEAD (no branch)\n")

	if !snapshot.Available {
		t.Fatal("expected snapshot to be available")
	}
	if !snapshot.Detached || snapshot.Branch != "HEAD" {
		t.Fatalf("unexpected detached head state: %+v", snapshot)
	}
}

func TestParseGitStatusHandlesUnbornBranch(t *testing.T) {
	snapshot := parseGitStatus("## No commits yet on main\n?? hello.txt\n")

	if snapshot.Branch != "main" || snapshot.Detached {
		t.Fatalf("unexpected unborn branch state: %+v", snapshot)
	}
	if snapshot.Untracked != 1 {
		t.Fatalf("unexpected untracked count: %d", snapshot.Untracked)
	}
}
