package console

import (
	"testing"
	"time"
)

func TestStatusElapsedSuffixShortWait(t *testing.T) {
	if got := statusElapsedSuffix(900 * time.Millisecond); got != "" {
		t.Fatalf("expected empty suffix for short wait, got %q", got)
	}
}

func TestStatusElapsedSuffixSeconds(t *testing.T) {
	if got := statusElapsedSuffix(12 * time.Second); got != " · 12s" {
		t.Fatalf("unexpected seconds suffix: %q", got)
	}
}

func TestStatusElapsedSuffixMinutes(t *testing.T) {
	if got := statusElapsedSuffix(2*time.Minute + 5*time.Second); got != " · 2m05s" {
		t.Fatalf("unexpected minute suffix: %q", got)
	}
}
