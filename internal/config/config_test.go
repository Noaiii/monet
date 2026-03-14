package config

import "testing"

func TestLoadUsesLocaleBasedLanguageFallback(t *testing.T) {
	t.Setenv("MONET_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "zh_CN.UTF-8")

	env := Load()
	if env.Language != "zh" {
		t.Fatalf("expected zh language fallback, got %q", env.Language)
	}
}

func TestLoadUsesEnglishFallbackWhenLocaleIsNotChinese(t *testing.T) {
	t.Setenv("MONET_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")

	env := Load()
	if env.Language != "en" {
		t.Fatalf("expected en language fallback, got %q", env.Language)
	}
}

func TestLoadParsesRequestTimeoutFromEnv(t *testing.T) {
	t.Setenv("OPENAI_REQUEST_TIMEOUT_SEC", "480")

	env := Load()
	if env.RequestTimeoutSec != 480 {
		t.Fatalf("expected request timeout 480, got %d", env.RequestTimeoutSec)
	}
}

func TestLoadReadsColorAndThemeFromEnv(t *testing.T) {
	t.Setenv("MONET_COLOR", "always")
	t.Setenv("MONET_THEME", "sunset")

	env := Load()
	if env.ColorMode != "always" {
		t.Fatalf("expected color mode always, got %q", env.ColorMode)
	}
	if env.Theme != "sunset" {
		t.Fatalf("expected theme sunset, got %q", env.Theme)
	}
}
