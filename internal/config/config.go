// Package config holds what the first-run setup writes: the OpenRouter key and the model.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const DefaultModel = "anthropic/claude-haiku-5.5"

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

// Path is the config file.
func Path() string { return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "config.json") }

// DBPath is the SQLite file.
func DBPath() string {
	if p := os.Getenv("DAYLINE_DB"); p != "" {
		return p
	}
	return filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "dayline.db")
}

// Load reports whether a config file exists, so the caller can run the wizard.
func Load() (Config, bool) {
	var c Config
	b, err := os.ReadFile(Path())
	found := err == nil && json.Unmarshal(b, &c) == nil
	if k := os.Getenv("OPENROUTER_API_KEY"); k != "" {
		c.APIKey = k
	}
	if m := os.Getenv("DAYLINE_MODEL"); m != "" {
		c.Model = m
	}
	if c.Model == "" {
		c.Model = DefaultModel
	}
	return c, found
}

// Save writes the config, readable only by its owner.
func Save(c Config) error {
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(Path(), b, 0o600) // holds the API key: owner only
}
