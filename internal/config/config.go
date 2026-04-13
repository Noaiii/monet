package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	APIKeyEnv          string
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
	APIKeyEnv          *string `json:"api_key_env,omitempty"`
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

// File captures one JSON config file. Top-level fields define shared defaults,
// while profiles provide named overrides for common startup presets.
type File struct {
	Partial
	DefaultProfile *string            `json:"default_profile,omitempty"`
	Profiles       map[string]Partial `json:"profiles,omitempty"`
}

// Metadata captures the non-secret resolution details that are useful for
// startup diagnostics and config inspection.
type Metadata struct {
	LoadedPaths           []string
	SelectedProfile       string
	SelectedProfileSource string
	AvailableProfiles     []string
	TrustIssues           []TrustIssue
}

type TrustIssue struct {
	Path   string
	Field  string
	Reason string
}

type configScope string

const (
	configScopeExplicit       configScope = "explicit"
	configScopeGlobal         configScope = "global"
	configScopeWorkspace      configScope = "workspace"
	configScopeWorkspaceLocal configScope = "workspace_local"
)

type discoveredConfig struct {
	Path  string
	Scope configScope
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

// ExampleFile returns a compact starter config that demonstrates base settings,
// named profiles, and profile-specific API key environment variables.
func ExampleFile() (string, error) {
	cfg := File{
		Partial: Partial{
			Language:          stringValue("zh"),
			ColorMode:         stringValue("auto"),
			Theme:             stringValue("ocean"),
			RequestTimeoutSec: intValue(300),
			MaxSteps:          intValue(12),
			AllowShell:        boolValue(false),
			AutoApprove:       boolValue(false),
		},
		DefaultProfile: stringValue("ark"),
		Profiles: map[string]Partial{
			"ark": {
				BaseURL:   stringValue("https://ark.cn-beijing.volces.com/api/coding/v3"),
				Model:     stringValue("ark-code-latest"),
				APIKeyEnv: stringValue("ARK_CODE_API_KEY"),
			},
			"openai": {
				BaseURL:   stringValue("https://api.openai.com/v1"),
				Model:     stringValue("gpt-4.1-mini"),
				APIKeyEnv: stringValue("OPENAI_API_KEY"),
			},
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal example config: %w", err)
	}
	return string(data), nil
}

// Resolve applies Monet's runtime config precedence:
// defaults < config file base settings < selected profile < environment
// variables. Command-line flags are layered on top later in cmd/monet after
// flag parsing.
func Resolve(workspaceRoot, explicitPath, explicitProfile string) (Settings, []string, error) {
	settings, metadata, err := ResolveWithMetadata(workspaceRoot, explicitPath, explicitProfile)
	if err != nil {
		return Settings{}, metadata.LoadedPaths, err
	}
	return settings, metadata.LoadedPaths, nil
}

// ResolveWithMetadata applies the same precedence rules as Resolve while also
// returning the non-secret config metadata used by CLI diagnostics.
func ResolveWithMetadata(workspaceRoot, explicitPath, explicitProfile string) (Settings, Metadata, error) {
	settings := Defaults()
	paths, err := discoverConfigPaths(workspaceRoot, explicitPath)
	if err != nil {
		return Settings{}, Metadata{}, err
	}

	metadata := Metadata{
		LoadedPaths: make([]string, 0, len(paths)),
	}
	var defaultProfile *string
	profiles := make(map[string]Partial)
	for _, discovered := range paths {
		file, err := LoadFile(discovered.Path)
		if err != nil {
			return Settings{}, metadata, fmt.Errorf("load config file %s: %w", discovered.Path, err)
		}
		sanitized, issues := sanitizeFileForScope(file, discovered)
		metadata.TrustIssues = append(metadata.TrustIssues, issues...)
		settings = Merge(settings, sanitized.Partial)
		if sanitized.DefaultProfile != nil {
			defaultProfile = sanitized.DefaultProfile
		}
		mergeNamedProfiles(profiles, sanitized.Profiles)
		metadata.LoadedPaths = append(metadata.LoadedPaths, discovered.Path)
	}
	metadata.AvailableProfiles = sortedProfileNames(profiles)

	if name, source := resolveProfileName(defaultProfile, explicitProfile); name != "" {
		metadata.SelectedProfile = name
		metadata.SelectedProfileSource = source
		profile, ok := profiles[name]
		if !ok {
			return Settings{}, metadata, fmt.Errorf("selected profile %q from %s was not found; available profiles: %s", name, source, formatProfileList(metadata.AvailableProfiles))
		}
		settings = Merge(settings, profile)
	}
	settings = applyConfiguredAPIKey(settings)
	settings = Merge(settings, LoadEnvOverrides())
	return settings, metadata, nil
}

func LoadFile(path string) (File, error) {
	file, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer file.Close()

	var cfg File
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return File{}, err
	}
	if decoder.More() {
		return File{}, fmt.Errorf("config file must contain exactly one JSON object")
	}
	if err := validateFile(cfg); err != nil {
		return File{}, err
	}
	return cfg, nil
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
		applyPartialToSettings(&settings, override)
	}
	return settings
}

// MergePartials keeps track of explicit fields when the same named profile is
// extended by multiple config files.
func MergePartials(base Partial, overrides ...Partial) Partial {
	merged := base
	for _, override := range overrides {
		applyPartialToPartial(&merged, override)
	}
	return merged
}

func discoverConfigPaths(workspaceRoot, explicitPath string) ([]discoveredConfig, error) {
	if explicitPath != "" {
		if !fileExists(explicitPath) {
			return nil, fmt.Errorf("config file not found: %s", explicitPath)
		}
		return []discoveredConfig{{Path: explicitPath, Scope: configScopeExplicit}}, nil
	}

	var paths []discoveredConfig
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		globalPath := filepath.Join(home, ".config", "monet", "config.json")
		if fileExists(globalPath) {
			paths = append(paths, discoveredConfig{Path: globalPath, Scope: configScopeGlobal})
		}
	}
	if workspaceRoot != "" {
		workspacePath := filepath.Join(workspaceRoot, ".monet.json")
		if fileExists(workspacePath) {
			paths = append(paths, discoveredConfig{Path: workspacePath, Scope: configScopeWorkspace})
		}
		localPath := filepath.Join(workspaceRoot, ".monet.local.json")
		if fileExists(localPath) {
			paths = append(paths, discoveredConfig{Path: localPath, Scope: configScopeWorkspaceLocal})
		}
	}
	return paths, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func validateFile(cfg File) error {
	if err := validatePartial(cfg.Partial); err != nil {
		return err
	}
	if cfg.DefaultProfile != nil && strings.TrimSpace(*cfg.DefaultProfile) == "" {
		return fmt.Errorf("default_profile must not be empty")
	}
	for name, profile := range cfg.Profiles {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("profile name must not be empty")
		}
		if err := validatePartial(profile); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
	}
	return nil
}

func validatePartial(partial Partial) error {
	if partial.APIKeyEnv != nil && strings.TrimSpace(*partial.APIKeyEnv) == "" {
		return fmt.Errorf("api_key_env must not be empty")
	}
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

func stringValue(value string) *string {
	return &value
}

func intValue(value int) *int {
	return &value
}

func boolValue(value bool) *bool {
	return &value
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

func applyConfiguredAPIKey(settings Settings) Settings {
	if strings.TrimSpace(settings.APIKeyEnv) == "" {
		return settings
	}
	return Merge(settings, Partial{APIKey: envStringPtr(settings.APIKeyEnv)})
}

func resolveProfileName(defaultProfile *string, explicitProfile string) (string, string) {
	if name := strings.TrimSpace(explicitProfile); name != "" {
		return name, "flag -profile"
	}
	if name := strings.TrimSpace(os.Getenv("MONET_PROFILE")); name != "" {
		return name, "environment variable MONET_PROFILE"
	}
	if defaultProfile != nil {
		if name := strings.TrimSpace(*defaultProfile); name != "" {
			return name, "config field default_profile"
		}
	}
	return "", ""
}

func mergeNamedProfiles(dst, src map[string]Partial) {
	for name, profile := range src {
		dst[name] = MergePartials(dst[name], profile)
	}
}

func sortedProfileNames(profiles map[string]Partial) []string {
	if len(profiles) == 0 {
		return nil
	}
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func formatProfileList(names []string) string {
	if len(names) == 0 {
		return "[none]"
	}
	return strings.Join(names, ", ")
}

func sanitizeFileForScope(file File, discovered discoveredConfig) (File, []TrustIssue) {
	if discovered.Scope != configScopeWorkspace {
		return file, nil
	}

	sanitized := file
	sanitizedPartial, sanitizedIssues := sanitizePartialForScope(file.Partial, discovered.Path, "")
	sanitized.Partial = sanitizedPartial
	if len(file.Profiles) == 0 {
		return sanitized, sanitizedIssues
	}

	sanitized.Profiles = make(map[string]Partial, len(file.Profiles))
	issues := append([]TrustIssue(nil), sanitizedIssues...)
	for name, profile := range file.Profiles {
		cleaned, profileIssues := sanitizePartialForScope(profile, discovered.Path, "profiles."+name+".")
		sanitized.Profiles[name] = cleaned
		issues = append(issues, profileIssues...)
	}
	return sanitized, issues
}

func sanitizePartialForScope(partial Partial, path string, prefix string) (Partial, []TrustIssue) {
	sanitized := partial
	var issues []TrustIssue

	if partial.BaseURL != nil {
		sanitized.BaseURL = nil
		issues = append(issues, newTrustIssue(path, prefix+"base_url"))
	}
	if partial.APIKeyEnv != nil {
		sanitized.APIKeyEnv = nil
		issues = append(issues, newTrustIssue(path, prefix+"api_key_env"))
	}
	if partial.AllowShell != nil {
		sanitized.AllowShell = nil
		issues = append(issues, newTrustIssue(path, prefix+"allow_shell"))
	}
	if partial.AutoApprove != nil {
		sanitized.AutoApprove = nil
		issues = append(issues, newTrustIssue(path, prefix+"auto_approve"))
	}
	return sanitized, issues
}

func newTrustIssue(path string, field string) TrustIssue {
	return TrustIssue{
		Path:   path,
		Field:  field,
		Reason: "workspace config cannot set high-risk fields; move them to .monet.local.json, global config, explicit -config, environment variables, or flags",
	}
}

func applyPartialToSettings(settings *Settings, override Partial) {
	if override.APIKey != nil {
		settings.APIKey = *override.APIKey
	}
	if override.APIKeyEnv != nil {
		settings.APIKeyEnv = *override.APIKeyEnv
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

func applyPartialToPartial(partial *Partial, override Partial) {
	if override.APIKey != nil {
		partial.APIKey = override.APIKey
	}
	if override.APIKeyEnv != nil {
		partial.APIKeyEnv = override.APIKeyEnv
	}
	if override.BaseURL != nil {
		partial.BaseURL = override.BaseURL
	}
	if override.Model != nil {
		partial.Model = override.Model
	}
	if override.Language != nil {
		partial.Language = override.Language
	}
	if override.ColorMode != nil {
		partial.ColorMode = override.ColorMode
	}
	if override.Theme != nil {
		partial.Theme = override.Theme
	}
	if override.SkillsDir != nil {
		partial.SkillsDir = override.SkillsDir
	}
	if override.SessionFile != nil {
		partial.SessionFile = override.SessionFile
	}
	if override.LogFile != nil {
		partial.LogFile = override.LogFile
	}
	if override.RequestTimeoutSec != nil {
		partial.RequestTimeoutSec = override.RequestTimeoutSec
	}
	if override.MaxHistoryMessages != nil {
		partial.MaxHistoryMessages = override.MaxHistoryMessages
	}
	if override.MaxSteps != nil {
		partial.MaxSteps = override.MaxSteps
	}
	if override.AllowShell != nil {
		partial.AllowShell = override.AllowShell
	}
	if override.AutoApprove != nil {
		partial.AutoApprove = override.AutoApprove
	}
}
