package config

import (
	"os"
	"strconv"
	"strings"
)

type Env struct {
	APIKey            string
	BaseURL           string
	Model             string
	Language          string
	ColorMode         string
	Theme             string
	RequestTimeoutSec int
}

func Load() Env {
	return Env{
		APIKey:            os.Getenv("OPENAI_API_KEY"),
		BaseURL:           envOrDefault("OPENAI_BASE_URL", "https://api.openai.com/v1"),
		Model:             envOrDefault("OPENAI_MODEL", "gpt-4.1-mini"),
		Language:          envLanguage(),
		ColorMode:         envOrDefault("MONET_COLOR", "auto"),
		Theme:             envOrDefault("MONET_THEME", "default"),
		RequestTimeoutSec: envIntOrDefault("OPENAI_REQUEST_TIMEOUT_SEC", 300),
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func envLanguage() string {
	if value := strings.TrimSpace(os.Getenv("MONET_LANG")); value != "" {
		return value
	}

	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if localeLooksChinese(os.Getenv(key)) {
			return "zh"
		}
	}
	return "en"
}

func localeLooksChinese(value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	return strings.HasPrefix(value, "zh") || strings.Contains(value, "zh_")
}
