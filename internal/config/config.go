package config

import "os"

type Env struct {
	APIKey  string
	BaseURL string
	Model   string
}

func Load() Env {
	return Env{
		APIKey:  os.Getenv("OPENAI_API_KEY"),
		BaseURL: envOrDefault("OPENAI_BASE_URL", "https://api.openai.com/v1"),
		Model:   envOrDefault("OPENAI_MODEL", "gpt-4.1-mini"),
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
