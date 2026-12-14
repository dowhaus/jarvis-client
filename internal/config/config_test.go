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
}

func TestLoadFromExplicitPathAndOverrides(t *testing.T) {
	t.Setenv("JARVIS_API_KEY", "")
	t.Setenv("LITELLM_API_KEY", "")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"base_url":"https://example.com/v1","api_key":"file-key","model":"m1","system_prompt":"sys"}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(path, nil, config.Config{Model: "override-model"})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.BaseURL != "https://example.com/v1" || cfg.APIKey != "file-key" || cfg.Model != "override-model" || cfg.SystemPrompt != "sys" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadSearchDirsAndEnvFallback(t *testing.T) {
	dir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("JARVIS_API_KEY", "")
	t.Setenv("LITELLM_API_KEY", "litellm-env-key")

	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"api_key":"file-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load("", []string{dir}, config.Config{})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.APIKey != "litellm-env-key" {
		t.Fatalf("APIKey = %q, want litellm-env-key", cfg.APIKey)
	}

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

	if _, err := config.Load("", []string{t.TempDir()}, config.Config{}); err == nil {
		t.Fatal("expected validation error when no api_key is configured")
	}
}
