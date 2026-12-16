package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const defaultModel = "anthropic/claude-haiku-5.5"

// Config is what the first-run wizard writes. Environment variables win over the file.
type Config struct {
	APIKey string `json:"openrouter_api_key"`
	Model  string `json:"model"`
}

func xdg(env, fallback string) string {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, "dayline")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback, "dayline")
}

func configPath() string { return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "config.json") }

func dbPath() string {
	if p := os.Getenv("DAYLINE_DB"); p != "" {
		return p
	}
	return filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "dayline.db")
}

// loadConfig reports whether a config file exists, so the caller can run the wizard.
func loadConfig() (Config, bool) {
	var c Config
	b, err := os.ReadFile(configPath())
	found := err == nil && json.Unmarshal(b, &c) == nil
	if k := os.Getenv("OPENROUTER_API_KEY"); k != "" {
		c.APIKey = k
	}
	if m := os.Getenv("DAYLINE_MODEL"); m != "" {
		c.Model = m
	}
	if c.Model == "" {
		c.Model = defaultModel
	}
	return c, found
}

func saveConfig(c Config) error {
	if err := os.MkdirAll(filepath.Dir(configPath()), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(configPath(), b, 0o600) // holds the API key: owner only
}
