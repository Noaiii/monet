package console

import (
	"strings"
	"testing"
)

func TestNewThemeAutoDisablesColorsWhenNotInteractive(t *testing.T) {
	theme, err := NewTheme("auto", "default", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}
	if got := theme.Prompt("monet> "); got != "monet> " {
		t.Fatalf("expected plain prompt, got %q", got)
	}
}

func TestNewThemeAlwaysEnablesColors(t *testing.T) {
	theme, err := NewTheme("always", "ocean", false)
	if err != nil {
		t.Fatalf("new theme: %v", err)
	}
	if got := theme.Title("Monet"); !strings.Contains(got, "\x1b[") {
		t.Fatalf("expected ANSI color, got %q", got)
	}
}

func TestNewThemeRejectsUnsupportedTheme(t *testing.T) {
	if _, err := NewTheme("auto", "unknown", true); err == nil {
		t.Fatal("expected unsupported theme error")
	}
}
