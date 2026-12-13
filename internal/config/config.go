// Package config loads ~/.config/orch/config.yaml and finds the data folders.
package config

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Project struct {
	Path       string `yaml:"path"`
	Model      string `yaml:"model,omitempty"`
	Effort     string `yaml:"effort,omitempty"`
	Permission string `yaml:"permission,omitempty"`
}

type Vault struct {
	Path  string `yaml:"path"`
	Write bool   `yaml:"write"` // vault writes are off unless this is true
}

type Config struct {
	Vault                     Vault              `yaml:"vault"`
	TasksDir                  string             `yaml:"tasks_dir"`
	MaxLiveSessions           int                `yaml:"max_live_sessions"`
	CleanupScheduledAfterDays int                `yaml:"cleanup_scheduled_after_days"`
	AllowBypassPermissions    bool               `yaml:"allow_bypass_permissions"`
	OptimizerModel            string             `yaml:"optimizer_model"`
	ClaudePath                string             `yaml:"claude_path"`
	Editor                    string             `yaml:"editor"`
	Models                    []string           `yaml:"models"`
	Projects                  map[string]Project `yaml:"projects"`
}

func home() string { h, _ := os.UserHomeDir(); return h }

func xdg(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return filepath.Join(v, "orch")
	}
	return filepath.Join(home(), fallback, "orch")
}

// ConfigDir and DataDir ignore os.UserConfigDir on purpose: same paths on macOS and Linux.
func ConfigDir() string { return xdg("XDG_CONFIG_HOME", ".config") }
func DataDir() string   { return xdg("XDG_DATA_HOME", ".local/share") }
func Path() string      { return filepath.Join(ConfigDir(), "config.yaml") }

// ExpandHome turns a leading ~ into the home folder.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(home(), p[1:])
	}
	return p
}

func defaults() Config {
	return Config{
		TasksDir:                  filepath.Join(DataDir(), "tasks"),
		MaxLiveSessions:           3,
		CleanupScheduledAfterDays: 7,
		OptimizerModel:            "sonnet",
		Models:                    []string{"fable", "opus", "sonnet", "haiku", "claude-fable-5-2", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"},
	}
}

// Load reads the config file. A missing file gives the defaults.
func Load() (Config, error) {
	cfg := defaults()
	data, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	cfg.TasksDir = ExpandHome(cfg.TasksDir)
	cfg.Vault.Path = ExpandHome(cfg.Vault.Path)
	for k, p := range cfg.Projects {
		p.Path = ExpandHome(p.Path)
		cfg.Projects[k] = p
	}
	return cfg, nil
}

// Project finds a project by name. "vault" is built in when vault.path is set.
func (c Config) Project(name string) (Project, bool) {
	if p, ok := c.Projects[name]; ok {
		return p, true
	}
	if name == "vault" && c.Vault.Path != "" {
		return Project{Path: c.Vault.Path}, true
	}
	return Project{}, false
}

// ProjectNames lists project names, including the built-in "vault".
func (c Config) ProjectNames() []string {
	var names []string
	for k := range c.Projects {
		names = append(names, k)
	}
	if _, ok := c.Projects["vault"]; !ok && c.Vault.Path != "" {
		names = append(names, "vault")
	}
	sort.Strings(names)
	return names
}
