// Package config loads and merges jarvis-client configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultBaseURL is the default OpenAI-compatible LiteLLM endpoint.
	DefaultBaseURL = "https://llm.dowhaus.com/v1"
	// DefaultModel is the default model route name in LiteLLM.
	DefaultModel = "jarvis"
	// DefaultSystemPrompt is the default system prompt for Jarvis.
	DefaultSystemPrompt = "You are Jarvis, a concise Home Assistant voice assistant. Reply in 1-2 short spoken sentences. Use Home Assistant tools for smart-home requests."
)

// Config holds runtime settings for jarvis-client.
type Config struct {
	BaseURL      string   `json:"base_url"`
	APIKey       string   `json:"api_key"`
	Model        string   `json:"model"`
	SystemPrompt string   `json:"system_prompt"`
	HAURL        string   `json:"ha_url"`
	HAToken      string   `json:"ha_token"`
	HADomains    []string `json:"ha_domains"`
}

// Defaults returns a Config populated with default values.
func Defaults() Config {
	return Config{
		BaseURL:      DefaultBaseURL,
		Model:        DefaultModel,
		SystemPrompt: DefaultSystemPrompt,
	}
}

// Load reads configuration from explicitPath if non-empty, or the first existing
// config.json in searchDirs or ~/.config/jarvis-client/config.json, then applies
// environment variables (JARVIS_API_KEY or LITELLM_API_KEY) and overrides.
func Load(explicitPath string, searchDirs []string, overrides Config) (Config, error) {
	cfg := Defaults()

	path, err := resolvePath(explicitPath, searchDirs)
	if err != nil {
		return Config{}, err
	}
	if path != "" {
		fileCfg, err := readFile(path)
		if err != nil {
			return Config{}, err
		}
		cfg = cfg.merge(fileCfg)
	}

	if envKey := os.Getenv("JARVIS_API_KEY"); envKey != "" {
		cfg.APIKey = envKey
	} else if envKey := os.Getenv("LITELLM_API_KEY"); envKey != "" {
		cfg.APIKey = envKey
	}

	if envURL := os.Getenv("HASS_URL"); envURL != "" {
		cfg.HAURL = envURL
	}
	if envTok := os.Getenv("HASS_TOKEN"); envTok != "" {
		cfg.HAToken = envTok
	}
	if cfg.HAURL == "" || cfg.HAToken == "" {
		envFileURL, envFileTok := readHomeAssistantEnv()
		if cfg.HAURL == "" && envFileURL != "" {
			cfg.HAURL = envFileURL
		}
		if cfg.HAToken == "" && envFileTok != "" {
			cfg.HAToken = envFileTok
		}
	}

	cfg = cfg.merge(overrides)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks that required configuration fields are present.
func (c Config) Validate() error {
	if strings.TrimSpace(c.BaseURL) == "" {
		return errors.New("config: base_url is required")
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return errors.New("config: api_key is required (set in config.json, JARVIS_API_KEY, LITELLM_API_KEY, or --api-key)")
	}
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("config: model is required")
	}
	if (strings.TrimSpace(c.HAURL) == "") != (strings.TrimSpace(c.HAToken) == "") {
		return errors.New("config: ha_url and ha_token must both be set when Home Assistant is enabled")
	}
	return nil
}

func (c Config) merge(other Config) Config {
	if strings.TrimSpace(other.BaseURL) != "" {
		c.BaseURL = strings.TrimSpace(other.BaseURL)
	}
	if strings.TrimSpace(other.APIKey) != "" {
		c.APIKey = strings.TrimSpace(other.APIKey)
	}
	if strings.TrimSpace(other.Model) != "" {
		c.Model = strings.TrimSpace(other.Model)
	}
	if strings.TrimSpace(other.SystemPrompt) != "" {
		c.SystemPrompt = strings.TrimSpace(other.SystemPrompt)
	}
	if strings.TrimSpace(other.HAURL) != "" {
		c.HAURL = strings.TrimSpace(other.HAURL)
	}
	if strings.TrimSpace(other.HAToken) != "" {
		c.HAToken = strings.TrimSpace(other.HAToken)
	}
	if len(other.HADomains) > 0 {
		c.HADomains = append([]string(nil), other.HADomains...)
	}
	return c
}

func resolvePath(explicitPath string, searchDirs []string) (string, error) {
	if explicitPath != "" {
		if _, err := os.Stat(explicitPath); err != nil {
			return "", fmt.Errorf("config file %q: %w", explicitPath, err)
		}
		return explicitPath, nil
	}

	candidates := make([]string, 0, len(searchDirs)+1)
	for _, dir := range searchDirs {
		if dir != "" {
			candidates = append(candidates, filepath.Join(dir, "config.json"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".config", "jarvis-client", "config.json"))
	}

	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", nil
}

func readFile(path string) (Config, error) {
	// #nosec G304 -- path is resolved from explicit --config flag or standard config locations
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}
	return cfg, nil
}

func readHomeAssistantEnv() (string, string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ""
	}
	// #nosec G304 -- reads standard user homeassistant env file
	data, err := os.ReadFile(filepath.Join(home, ".config", "homeassistant", "env"))
	if err != nil {
		return "", ""
	}
	var url, token string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "HASS_URL":
			url = v
		case "HASS_TOKEN":
			token = v
		}
	}
	return url, token
}
