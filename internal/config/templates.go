package config

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// TemplatesDir holds saved prompts: ~/.config/orch/templates/*.md
func TemplatesDir() string { return filepath.Join(ConfigDir(), "templates") }

// Templates lists template names (file names without .md).
func Templates() []string {
	entries, _ := os.ReadDir(TemplatesDir())
	var names []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".md"); ok && !e.IsDir() {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// Template reads one template's text.
func Template(name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(TemplatesDir(), filepath.Base(name)+".md"))
	return strings.TrimSpace(string(data)), err
}

// DefaultTemplates are written by `orch template init`.
var DefaultTemplates = map[string]string{
	"morning-brief": `Make my plan for today. Read today's daily note and the Tracks notes in this folder.
List at most 3 personal items, in the order I should do them, and the tasks that are due soon.
Write nothing to any file. Answer in plain, short sentences.`,
	"weekly-review": `Write a draft weekly review. Read this week's daily notes and the task files.
List: tasks finished, lessons ticked, and sessions started, per project. Keep it short.
Write nothing to any file.`,
}

// InstallDefaultTemplates writes the default templates that do not exist yet. It returns their names.
func InstallDefaultTemplates() ([]string, error) {
	if err := os.MkdirAll(TemplatesDir(), 0o755); err != nil {
		return nil, err
	}
	var written []string
	for name, text := range DefaultTemplates {
		path := filepath.Join(TemplatesDir(), name+".md")
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if err := os.WriteFile(path, []byte(text+"\n"), 0o644); err != nil {
			return written, err
		}
		written = append(written, name)
	}
	sort.Strings(written)
	return written, nil
}
