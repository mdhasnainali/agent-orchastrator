// Package config loads ~/.config/orch/config.yaml and finds the data folders.
package config

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Repo is one git repository of a project.
type Repo struct {
	Path   string `yaml:"path"`
	Prefix string `yaml:"prefix,omitempty"` // branch and session names are [prefix-]<task>-<hash>
	Layout string `yaml:"layout,omitempty"` // "bare" or "clone"; empty means detect
	Remote string `yaml:"remote,omitempty"` // git URL; orch clones it into Path when the folder is missing or empty
}

// Project is a named group of repos. Path is a shorthand for one repo called "main".
type Project struct {
	Path       string          `yaml:"path,omitempty"`
	Repos      map[string]Repo `yaml:"repos,omitempty"`
	Model      string          `yaml:"model,omitempty"`
	Effort     string          `yaml:"effort,omitempty"`
	Permission string          `yaml:"permission,omitempty"`
	// DiscordChannel gets this project's task threads; empty uses discord.default_channel.
	DiscordChannel string `yaml:"discord_channel,omitempty"`
	// Deleted hides the project everywhere. Old versions set it instead of removing the entry.
	Deleted bool `yaml:"deleted,omitempty"`
}

// Discord is the bot that posts task news. It is off while TokenFile is empty.
type Discord struct {
	TokenFile      string `yaml:"token_file"`
	UserID         string `yaml:"user_id"`         // only this user's messages are read
	DefaultChannel string `yaml:"default_channel"` // threads of tasks whose project has no channel
	GuildID        string `yaml:"guild_id"`        // your server: orch makes a channel per project and per goal there
}

// Channel is the channel that holds the threads of a project's tasks; "" when there is none.
func (c Config) Channel(project string) string {
	if p, ok := c.Projects[project]; ok && p.DiscordChannel != "" {
		return p.DiscordChannel
	}
	return c.Discord.DefaultChannel
}

type Config struct {
	Discord                   Discord            `yaml:"discord"`
	TasksDir                  string             `yaml:"tasks_dir"`
	MaxLiveSessions           int                `yaml:"max_live_sessions"`
	CleanupScheduledAfterDays int                `yaml:"cleanup_scheduled_after_days"`
	AllowBypassPermissions    bool               `yaml:"allow_bypass_permissions"`
	OptimizerModel            string             `yaml:"optimizer_model"`
	ClaudePath                string             `yaml:"claude_path"`
	Editor                    string             `yaml:"editor"`
	Icons                     string             `yaml:"icons"`         // "ascii" draws the symbols with plain characters
	ReduceMotion              bool               `yaml:"reduce_motion"` // a still spinner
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
		TasksDir:                  filepath.Join(ConfigDir(), "tasks"),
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
		cfg.TasksDir = moveOldTasks(cfg.TasksDir)
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	cfg.TasksDir = moveOldTasks(ExpandHome(cfg.TasksDir))
	for k, p := range cfg.Projects {
		if p.Deleted {
			delete(cfg.Projects, k)
		}
	}
	cfg.Discord.TokenFile = ExpandHome(cfg.Discord.TokenFile)
	for k, p := range cfg.Projects {
		cfg.Projects[k] = p.normalized(ExpandHome)
	}
	return cfg, nil
}

// moveOldTasks moves the tasks folder from the data folder (before v0.5) to the config folder, once.
// It returns the folder to use: the old one when the move fails, or when tasks_dir points elsewhere.
func moveOldTasks(dir string) string {
	old := filepath.Join(DataDir(), "tasks")
	if dir != filepath.Join(ConfigDir(), "tasks") {
		return dir
	}
	if _, err := os.Stat(old); err != nil {
		return dir
	}
	if _, err := os.Stat(dir); err == nil {
		return dir // both exist: never mix them; the new one wins
	}
	if os.MkdirAll(filepath.Dir(dir), 0o755) != nil || os.Rename(old, dir) != nil {
		return old
	}
	return dir
}

// Tilde is the reverse of ExpandHome: the home folder at the start of p becomes ~.
func Tilde(p string) string {
	if h := home(); h != "" && strings.HasPrefix(p, h+"/") {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

// NeedsClone is true when the repo has a remote and its folder is missing or empty.
func (r Repo) NeedsClone() bool {
	if r.Remote == "" {
		return false
	}
	entries, err := os.ReadDir(ExpandHome(r.Path))
	return err != nil && os.IsNotExist(err) || err == nil && len(entries) == 0
}

// MainRepo is the repo name that Path stands for.
const MainRepo = "main"

// normalized expands ~ and turns Path into the repo "main".
func (p Project) normalized(expand func(string) string) Project {
	repos := map[string]Repo{}
	for k, r := range p.Repos {
		r.Path = expand(r.Path)
		repos[k] = r
	}
	if p.Path != "" && len(repos) == 0 {
		repos[MainRepo] = Repo{Path: expand(p.Path)}
	}
	p.Path, p.Repos = expand(p.Path), repos
	return p
}

// RepoNames lists the repo names of a project, sorted.
func (p Project) RepoNames() []string {
	var names []string
	for k := range p.Repos {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Project finds a project by name.
func (c Config) Project(name string) (Project, bool) {
	if p, ok := c.Projects[name]; ok {
		return p.normalized(func(s string) string { return s }), true
	}
	return Project{}, false
}

// ProjectNames lists project names.
func (c Config) ProjectNames() []string {
	var names []string
	for k := range c.Projects {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
