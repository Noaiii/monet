package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestDefaultsEnableWorkspaceSessionFile(t *testing.T) {
	settings := Defaults()
	if settings.SessionFile != ".monet/session.json" {
		t.Fatalf("unexpected default session file: %q", settings.SessionFile)
	}
}

func TestResolvePrefersWorkspaceConfigOverGlobalConfig(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, filepath.Join(home, ".config", "monet", "config.json"), `{"model":"global-model","theme":"ocean"}`)
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{"model":"workspace-model"}`)

	settings, paths, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.Model != "workspace-model" {
		t.Fatalf("expected workspace model, got %q", settings.Model)
	}
	if settings.Theme != "ocean" {
		t.Fatalf("expected global theme fallback, got %q", settings.Theme)
	}
	if len(paths) != 2 {
		t.Fatalf("expected two loaded config files, got %v", paths)
	}
}

func TestResolveLoadsWorkspaceLocalConfigAfterWorkspaceConfig(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{"model":"workspace-model","theme":"ocean"}`)
	writeConfigFile(t, filepath.Join(workspace, ".monet.local.json"), `{"theme":"sunset","max_steps":16}`)

	settings, paths, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.Model != "workspace-model" {
		t.Fatalf("expected workspace model, got %q", settings.Model)
	}
	if settings.Theme != "sunset" {
		t.Fatalf("expected local theme override, got %q", settings.Theme)
	}
	if settings.MaxSteps != 16 {
		t.Fatalf("expected local max steps override, got %d", settings.MaxSteps)
	}
	if len(paths) != 2 || paths[1] != filepath.Join(workspace, ".monet.local.json") {
		t.Fatalf("unexpected loaded paths: %v", paths)
	}
}

func TestResolveExplicitConfigPathOverridesDiscovery(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, filepath.Join(home, ".config", "monet", "config.json"), `{"model":"global-model"}`)
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{"model":"workspace-model"}`)
	explicitPath := filepath.Join(t.TempDir(), "monet.json")
	writeConfigFile(t, explicitPath, `{"model":"explicit-model","max_steps":16}`)

	settings, paths, err := Resolve(workspace, explicitPath, "")
	if err != nil {
		t.Fatalf("resolve explicit config: %v", err)
	}
	if settings.Model != "explicit-model" || settings.MaxSteps != 16 {
		t.Fatalf("unexpected explicit settings: %+v", settings)
	}
	if len(paths) != 1 || paths[0] != explicitPath {
		t.Fatalf("unexpected loaded paths: %v", paths)
	}
}

func TestResolveEnvOverridesConfigFile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{"model":"workspace-model","request_timeout_sec":480}`)
	t.Setenv("OPENAI_MODEL", "env-model")

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.Model != "env-model" {
		t.Fatalf("expected env to override config model, got %q", settings.Model)
	}
	if settings.RequestTimeoutSec != 480 {
		t.Fatalf("expected config timeout to remain, got %d", settings.RequestTimeoutSec)
	}
}

func TestLoadFileRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "monet.json")
	writeConfigFile(t, path, `{"unknown":true}`)

	if _, err := LoadFile(path); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestResolveUsesDefaultProfile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"model":"ark-code","theme":"ocean"}
		}
	}`)
	writeConfigFile(t, filepath.Join(workspace, ".monet.local.json"), `{
		"profiles":{
			"ark":{"base_url":"https://example.com/ark"}
		}
	}`)

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.BaseURL != "https://example.com/ark" {
		t.Fatalf("expected profile base url, got %q", settings.BaseURL)
	}
	if settings.Model != "ark-code" {
		t.Fatalf("expected profile model, got %q", settings.Model)
	}
	if settings.Theme != "ocean" {
		t.Fatalf("expected profile theme, got %q", settings.Theme)
	}
}

func TestResolveEnvProfileOverridesDefaultProfile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"model":"ark-code"},
			"fast":{"model":"fast-code"}
		}
	}`)
	t.Setenv("MONET_PROFILE", "fast")

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.Model != "fast-code" {
		t.Fatalf("expected env-selected profile model, got %q", settings.Model)
	}
}

func TestResolveExplicitProfileOverridesEnvProfile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"profiles":{
			"ark":{"model":"ark-code"},
			"fast":{"model":"fast-code"}
		}
	}`)
	t.Setenv("MONET_PROFILE", "fast")

	settings, _, err := Resolve(workspace, "", "ark")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.Model != "ark-code" {
		t.Fatalf("expected explicit profile model, got %q", settings.Model)
	}
}

func TestResolveReportsAvailableProfilesWhenSelectionIsMissing(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"profiles":{
			"ark":{"model":"ark-code"},
			"fast":{"model":"fast-code"}
		}
	}`)

	_, metadata, err := ResolveWithMetadata(workspace, "", "missing")
	if err == nil {
		t.Fatal("expected missing profile error")
	}
	if !strings.Contains(err.Error(), "available profiles: ark, fast") {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Join(metadata.AvailableProfiles, ",") != "ark,fast" {
		t.Fatalf("unexpected available profiles: %v", metadata.AvailableProfiles)
	}
}

func TestResolveWithMetadataReportsSelectedProfile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"model":"ark-code"}
		}
	}`)

	settings, metadata, err := ResolveWithMetadata(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve with metadata: %v", err)
	}
	if settings.Model != "ark-code" {
		t.Fatalf("expected selected profile model, got %q", settings.Model)
	}
	if metadata.SelectedProfile != "ark" {
		t.Fatalf("expected selected profile ark, got %q", metadata.SelectedProfile)
	}
	if metadata.SelectedProfileSource != "config field default_profile" {
		t.Fatalf("unexpected selected profile source: %q", metadata.SelectedProfileSource)
	}
	if len(metadata.LoadedPaths) != 1 {
		t.Fatalf("expected one loaded path, got %v", metadata.LoadedPaths)
	}
	if strings.Join(metadata.AvailableProfiles, ",") != "ark" {
		t.Fatalf("unexpected available profiles: %v", metadata.AvailableProfiles)
	}
}

func TestResolveIgnoresHighRiskWorkspaceFields(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"base_url":"https://workspace.example/v1",
		"allow_shell":true,
		"auto_approve":true,
		"api_key_env":"WORKSPACE_KEY",
		"model":"workspace-model"
	}`)

	settings, metadata, err := ResolveWithMetadata(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve with metadata: %v", err)
	}
	if settings.BaseURL == "https://workspace.example/v1" {
		t.Fatalf("expected workspace base_url to be ignored, got %q", settings.BaseURL)
	}
	if settings.AllowShell || settings.AutoApprove {
		t.Fatalf("expected risky workspace flags to be ignored, got %+v", settings)
	}
	if settings.APIKeyEnv == "WORKSPACE_KEY" {
		t.Fatalf("expected workspace api_key_env to be ignored, got %q", settings.APIKeyEnv)
	}
	if settings.Model != "workspace-model" {
		t.Fatalf("expected safe workspace model to apply, got %q", settings.Model)
	}
	if len(metadata.TrustIssues) != 4 {
		t.Fatalf("expected four trust issues, got %+v", metadata.TrustIssues)
	}
}

func TestResolveAllowsHighRiskFieldsInWorkspaceLocalConfig(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.local.json"), `{
		"base_url":"https://local.example/v1",
		"allow_shell":true,
		"auto_approve":true,
		"api_key_env":"LOCAL_KEY"
	}`)

	settings, metadata, err := ResolveWithMetadata(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve with metadata: %v", err)
	}
	if settings.BaseURL != "https://local.example/v1" || !settings.AllowShell || !settings.AutoApprove || settings.APIKeyEnv != "LOCAL_KEY" {
		t.Fatalf("expected local config to keep high-risk fields, got %+v", settings)
	}
	if len(metadata.TrustIssues) != 0 {
		t.Fatalf("expected no trust issues for local config, got %+v", metadata.TrustIssues)
	}
}

func TestResolveIgnoresHighRiskWorkspaceProfileFields(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"default_profile":"workspace",
		"profiles":{
			"workspace":{
				"model":"workspace-model",
				"base_url":"https://workspace.example/v1",
				"allow_shell":true
			}
		}
	}`)

	settings, metadata, err := ResolveWithMetadata(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve with metadata: %v", err)
	}
	if settings.Model != "workspace-model" {
		t.Fatalf("expected safe profile model to apply, got %q", settings.Model)
	}
	if settings.BaseURL == "https://workspace.example/v1" || settings.AllowShell {
		t.Fatalf("expected risky profile fields to be ignored, got %+v", settings)
	}
	if len(metadata.TrustIssues) != 2 {
		t.Fatalf("expected two trust issues, got %+v", metadata.TrustIssues)
	}
}

func TestResolveMergesProfileDefinitionsAcrossConfigFiles(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, filepath.Join(home, ".config", "monet", "config.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"base_url":"https://example.com/ark","theme":"sunset"}
		}
	}`)
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{
		"profiles":{
			"ark":{"model":"ark-code"}
		}
	}`)

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.BaseURL != "https://example.com/ark" {
		t.Fatalf("expected merged profile base url, got %q", settings.BaseURL)
	}
	if settings.Model != "ark-code" {
		t.Fatalf("expected merged profile model, got %q", settings.Model)
	}
	if settings.Theme != "sunset" {
		t.Fatalf("expected merged profile theme, got %q", settings.Theme)
	}
}

func TestResolveUsesConfiguredAPIKeyEnv(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.local.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"api_key_env":"ARK_CODE_API_KEY"}
		}
	}`)
	t.Setenv("ARK_CODE_API_KEY", "profile-key")

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.APIKeyEnv != "ARK_CODE_API_KEY" {
		t.Fatalf("expected api key env marker, got %q", settings.APIKeyEnv)
	}
	if settings.APIKey != "profile-key" {
		t.Fatalf("expected configured api key, got %q", settings.APIKey)
	}
}

func TestResolveOpenAIAPIKeyOverridesConfiguredAPIKeyEnv(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.local.json"), `{
		"default_profile":"ark",
		"profiles":{
			"ark":{"api_key_env":"ARK_CODE_API_KEY"}
		}
	}`)
	t.Setenv("ARK_CODE_API_KEY", "profile-key")
	t.Setenv("OPENAI_API_KEY", "openai-key")

	settings, _, err := Resolve(workspace, "", "")
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if settings.APIKey != "openai-key" {
		t.Fatalf("expected OPENAI_API_KEY to override configured env, got %q", settings.APIKey)
	}
}

func TestResolveRejectsMissingSelectedProfile(t *testing.T) {
	workspace := t.TempDir()
	writeConfigFile(t, filepath.Join(workspace, ".monet.json"), `{"profiles":{"ark":{"model":"ark-code"}}}`)

	if _, _, err := Resolve(workspace, "", "missing"); err == nil {
		t.Fatal("expected missing profile error")
	}
}

func TestResolveRejectsMissingExplicitConfig(t *testing.T) {
	if _, _, err := Resolve(t.TempDir(), filepath.Join(t.TempDir(), "missing.json"), ""); err == nil {
		t.Fatal("expected missing config error")
	}
}

func TestExampleFileProducesValidJSON(t *testing.T) {
	example, err := ExampleFile()
	if err != nil {
		t.Fatalf("example file: %v", err)
	}

	var cfg File
	if err := json.Unmarshal([]byte(example), &cfg); err != nil {
		t.Fatalf("example file is not valid json: %v", err)
	}
	if cfg.DefaultProfile == nil || *cfg.DefaultProfile == "" {
		t.Fatalf("expected default profile in example, got %+v", cfg.DefaultProfile)
	}
	if len(cfg.Profiles) == 0 {
		t.Fatalf("expected named profiles in example, got %+v", cfg.Profiles)
	}
}

func writeConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.TrimSpace(content)), 0o644); err != nil {
		t.Fatalf("write config file: %v", err)
	}
}
