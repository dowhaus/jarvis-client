package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dowhaus/jarvis-client/internal/config"
)

func TestDefaultsAndValidate(t *testing.T) {
	cfg := config.Defaults()
	if cfg.BaseURL != config.DefaultBaseURL {
		t.Fatalf("BaseURL = %q, want %q", cfg.BaseURL, config.DefaultBaseURL)
	}
	if cfg.Model != config.DefaultModel {
		t.Fatalf("Model = %q, want %q", cfg.Model, config.DefaultModel)
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for missing api_key")
	}

	if err := (config.Config{APIKey: "k", Model: "m"}).Validate(); err == nil {
		t.Fatal("expected error for missing base_url")
	}
	if err := (config.Config{BaseURL: "http://x", APIKey: "k"}).Validate(); err == nil {
		t.Fatal("expected error for missing model")
	}
	if err := (config.Config{BaseURL: "http://x", APIKey: "k", Model: "m", HAURL: "https://ha.test"}).Validate(); err == nil {
		t.Fatal("expected error when ha_url is set without ha_token")
	}
}

func TestLoadFromExplicitPathAndOverrides(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("JARVIS_API_KEY", "")
	t.Setenv("LITELLM_API_KEY", "")
	t.Setenv("HASS_URL", "")
	t.Setenv("HASS_TOKEN", "")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"base_url":"https://example.com/v1","api_key":"file-key","model":"m1","system_prompt":"sys","ha_url":"https://ha.file","ha_token":"tok-file","ha_domains":["light"]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(path, nil, config.Config{Model: "override-model", HADomains: []string{"light", "switch"}})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.BaseURL != "https://example.com/v1" || cfg.APIKey != "file-key" || cfg.Model != "override-model" || cfg.SystemPrompt != "sys" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.HAURL != "https://ha.file" || cfg.HAToken != "tok-file" || len(cfg.HADomains) != 2 {
		t.Fatalf("unexpected HA config: %+v", cfg)
	}
}

func TestLoadSearchDirsAndEnvFallback(t *testing.T) {
	dir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("JARVIS_API_KEY", "")
	t.Setenv("LITELLM_API_KEY", "litellm-env-key")
	t.Setenv("HASS_URL", "")
	t.Setenv("HASS_TOKEN", "")

	haEnvDir := filepath.Join(homeDir, ".config", "homeassistant")
	if err := os.MkdirAll(haEnvDir, 0o700); err != nil {
		t.Fatal(err)
	}
	haEnv := "# comment\nexport HASS_URL=\"https://ha.envfile\"\nbadline\nHASS_TOKEN='tok-envfile'\n"
	if err := os.WriteFile(filepath.Join(haEnvDir, "env"), []byte(haEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"api_key":"file-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load("", []string{dir}, config.Config{})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.APIKey != "litellm-env-key" || cfg.HAURL != "https://ha.envfile" || cfg.HAToken != "tok-envfile" {
		t.Fatalf("unexpected envfile fallback: %+v", cfg)
	}

	t.Setenv("HASS_URL", "https://ha.env")
	t.Setenv("HASS_TOKEN", "tok-env")

	t.Setenv("JARVIS_API_KEY", "jarvis-env-key")
	cfg, err = config.Load("", []string{t.TempDir()}, config.Config{
		BaseURL: "https://override.test/v1",
		APIKey:  "flag-key",
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.APIKey != "flag-key" {
		t.Fatalf("APIKey = %q, want flag-key", cfg.APIKey)
	}

	cfg, err = config.Load("", []string{t.TempDir()}, config.Config{})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.APIKey != "jarvis-env-key" {
		t.Fatalf("APIKey = %q, want jarvis-env-key", cfg.APIKey)
	}
}

func TestLoadErrors(t *testing.T) {
	t.Setenv("JARVIS_API_KEY", "")
	t.Setenv("LITELLM_API_KEY", "")
	t.Setenv("HOME", t.TempDir())

	if _, err := config.Load(filepath.Join(t.TempDir(), "missing.json"), nil, config.Config{}); err == nil {
		t.Fatal("expected error for missing explicit path")
	}

	badDir := t.TempDir()
	badPath := filepath.Join(badDir, "config.json")
	if err := os.WriteFile(badPath, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(badPath, nil, config.Config{}); err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	unreadable := filepath.Join(badDir, "dir.json")
	if err := os.Mkdir(unreadable, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(unreadable, nil, config.Config{}); err == nil {
		t.Fatal("expected error reading directory as file")
	}

	t.Setenv("HOME", t.TempDir())
	if _, err := config.Load("", []string{t.TempDir()}, config.Config{APIKey: "k"}); err != nil {
		t.Fatalf("Load without homeassistant env failed: %v", err)
	}
	t.Setenv("HOME", "")
	if _, err := config.Load("", []string{t.TempDir()}, config.Config{}); err == nil {
		t.Fatal("expected validation error when no api_key is configured")
	}
}
