package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

type Settings struct {
	APIKey             string
	BaseURL            string
	Model              string
	Language           string
	ColorMode          string
	Theme              string
	SkillsDir          string
	SessionFile        string
	LogFile            string
	RequestTimeoutSec  int
	MaxHistoryMessages int
	MaxSteps           int
	AllowShell         bool
	AutoApprove        bool
}

type Partial struct {
	APIKey             *string `json:"-"`
	BaseURL            *string `json:"base_url,omitempty"`
	Model              *string `json:"model,omitempty"`
	Language           *string `json:"language,omitempty"`
	ColorMode          *string `json:"color,omitempty"`
	Theme              *string `json:"theme,omitempty"`
	SkillsDir          *string `json:"skills_dir,omitempty"`
	SessionFile        *string `json:"session_file,omitempty"`
	LogFile            *string `json:"log_file,omitempty"`
	RequestTimeoutSec  *int    `json:"request_timeout_sec,omitempty"`
	MaxHistoryMessages *int    `json:"max_history_messages,omitempty"`
	MaxSteps           *int    `json:"max_steps,omitempty"`
	AllowShell         *bool   `json:"allow_shell,omitempty"`
	AutoApprove        *bool   `json:"auto_approve,omitempty"`
}

func Load() Env {
	settings := Merge(Defaults(), LoadEnvOverrides())
	return Env{
		APIKey:            settings.APIKey,
		BaseURL:           settings.BaseURL,
		Model:             settings.Model,
		Language:          settings.Language,
		ColorMode:         settings.ColorMode,
		Theme:             settings.Theme,
		RequestTimeoutSec: settings.RequestTimeoutSec,
	}
}

func Defaults() Settings {
	return Settings{
		BaseURL:            "https://api.openai.com/v1",
		Model:              "gpt-4.1-mini",
		Language:           defaultLanguage(),
		ColorMode:          "auto",
		Theme:              "default",
		SkillsDir:          "skills",
		SessionFile:        ".monet/session.json",
		RequestTimeoutSec:  300,
		MaxHistoryMessages: 12,
		MaxSteps:           8,
	}
}

// Resolve applies Monet's runtime config precedence:
// defaults < config files < environment variables.
// Command-line flags are layered on top later in cmd/monet after flag parsing.
func Resolve(workspaceRoot, explicitPath string) (Settings, []string, error) {
	settings := Defaults()
	paths, err := discoverConfigPaths(workspaceRoot, explicitPath)
	if err != nil {
		return Settings{}, nil, err
	}

	loaded := make([]string, 0, len(paths))
	for _, path := range paths {
		partial, err := LoadFile(path)
		if err != nil {
			return Settings{}, loaded, fmt.Errorf("load config file %s: %w", path, err)
		}
		settings = Merge(settings, partial)
		loaded = append(loaded, path)
	}

	settings = Merge(settings, LoadEnvOverrides())
	return settings, loaded, nil
}

func LoadFile(path string) (Partial, error) {
	file, err := os.Open(path)
	if err != nil {
		return Partial{}, err
	}
	defer file.Close()

	var partial Partial
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&partial); err != nil {
		return Partial{}, err
	}
	if decoder.More() {
		return Partial{}, fmt.Errorf("config file must contain exactly one JSON object")
	}
	if err := validatePartial(partial); err != nil {
		return Partial{}, err
	}
	return partial, nil
}

func LoadEnvOverrides() Partial {
	return Partial{
		APIKey:            envStringPtr("OPENAI_API_KEY"),
		BaseURL:           envStringPtr("OPENAI_BASE_URL"),
		Model:             envStringPtr("OPENAI_MODEL"),
		Language:          envStringPtr("MONET_LANG"),
		ColorMode:         envStringPtr("MONET_COLOR"),
		Theme:             envStringPtr("MONET_THEME"),
		RequestTimeoutSec: envIntPtr("OPENAI_REQUEST_TIMEOUT_SEC"),
	}
}

// Merge applies only explicitly provided override fields so config layers can be
// combined without inventing zero values for settings the user never set.
func Merge(base Settings, overrides ...Partial) Settings {
	settings := base
	for _, override := range overrides {
		if override.APIKey != nil {
			settings.APIKey = *override.APIKey
		}
		if override.BaseURL != nil {
			settings.BaseURL = *override.BaseURL
		}
		if override.Model != nil {
			settings.Model = *override.Model
		}
		if override.Language != nil {
			settings.Language = *override.Language
		}
		if override.ColorMode != nil {
			settings.ColorMode = *override.ColorMode
		}
		if override.Theme != nil {
			settings.Theme = *override.Theme
		}
		if override.SkillsDir != nil {
			settings.SkillsDir = *override.SkillsDir
		}
		if override.SessionFile != nil {
			settings.SessionFile = *override.SessionFile
		}
		if override.LogFile != nil {
			settings.LogFile = *override.LogFile
		}
		if override.RequestTimeoutSec != nil {
			settings.RequestTimeoutSec = *override.RequestTimeoutSec
		}
		if override.MaxHistoryMessages != nil {
			settings.MaxHistoryMessages = *override.MaxHistoryMessages
		}
		if override.MaxSteps != nil {
			settings.MaxSteps = *override.MaxSteps
		}
		if override.AllowShell != nil {
			settings.AllowShell = *override.AllowShell
		}
		if override.AutoApprove != nil {
			settings.AutoApprove = *override.AutoApprove
		}
	}
	return settings
}

func discoverConfigPaths(workspaceRoot, explicitPath string) ([]string, error) {
	if explicitPath != "" {
		if !fileExists(explicitPath) {
			return nil, fmt.Errorf("config file not found: %s", explicitPath)
		}
		return []string{explicitPath}, nil
	}

	var paths []string
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		globalPath := filepath.Join(home, ".config", "monet", "config.json")
		if fileExists(globalPath) {
			paths = append(paths, globalPath)
		}
	}
	if workspaceRoot != "" {
		workspacePath := filepath.Join(workspaceRoot, ".monet.json")
		if fileExists(workspacePath) {
			paths = append(paths, workspacePath)
		}
	}
	return paths, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func validatePartial(partial Partial) error {
	for name, value := range map[string]*int{
		"request_timeout_sec":  partial.RequestTimeoutSec,
		"max_history_messages": partial.MaxHistoryMessages,
		"max_steps":            partial.MaxSteps,
	} {
		if value != nil && *value <= 0 {
			return fmt.Errorf("%s must be greater than zero", name)
		}
	}
	return nil
}

func envStringPtr(key string) *string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func envIntPtr(key string) *int {
	value, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return nil
	}
	return &parsed
}

func defaultLanguage() string {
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
