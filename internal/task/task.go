// Package task reads and writes task files (Markdown + YAML frontmatter) and runs files.
package task

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Task struct {
	ID           string   `yaml:"id"`
	Title        string   `yaml:"title"`
	Kind         string   `yaml:"kind,omitempty"`
	Deleted      string   `yaml:"deleted,omitempty"` // set by old versions (soft delete): such a file is hidden and never runs
	Goal         string   `yaml:"goal,omitempty"`    // kind plan: the id of the goal it makes the plan for
	Status       string   `yaml:"status,omitempty"`
	Project      string   `yaml:"project,omitempty"` // empty: no project; the task then needs Dir
	Repos        []string `yaml:"repos,omitempty"`   // repos of the project; one session each
	Lead         string   `yaml:"lead,omitempty"`    // the repo whose session gets the prompt; the others wait for it. Empty: the first repo
	Dir          string   `yaml:"dir,omitempty"`     // working folder of a task with no project
	Model        string   `yaml:"model,omitempty"`
	Effort       string   `yaml:"effort,omitempty"`
	Permission   string   `yaml:"permission,omitempty"`
	AllowedTools []string `yaml:"allowed_tools,omitempty"`
	AddDirs      []string `yaml:"add_dirs,omitempty"`
	Isolate      bool     `yaml:"isolate"`
	Start        string   `yaml:"start,omitempty"`
	BaseSession  string   `yaml:"base_session,omitempty"`
	Schedule     string   `yaml:"schedule,omitempty"`
	At           string   `yaml:"at,omitempty"`
	Catchup      string   `yaml:"catchup,omitempty"`
	Enabled      bool     `yaml:"enabled"`
	Created      string   `yaml:"created,omitempty"`
	Prompt       string   `yaml:"-"`
	Path         string   `yaml:"-"`
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug makes a lowercase file-name part from a title.
func Slug(title string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "task"
	}
	return s
}

// Parse reads a task file's bytes.
func Parse(data []byte) (Task, error) {
	var t Task
	t.Isolate, t.Enabled = true, true
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return t, errors.New("missing frontmatter (file must start with ---)")
	}
	front, body, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		if front, ok = bytes.CutSuffix(rest, []byte("\n---")); !ok {
			return t, errors.New("frontmatter is not closed with ---")
		}
	}
	if err := yaml.Unmarshal(front, &t); err != nil {
		return t, err
	}
	if t.ID == "" {
		return t, errors.New("missing id")
	}
	t.Prompt = strings.TrimSpace(string(body))
	return t, nil
}

// Marshal writes the task as a file.
func (t Task) Marshal() ([]byte, error) {
	front, err := yaml.Marshal(t)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(front) + "---\n" + t.Prompt + "\n"), nil
}

// RepoOrder is the task's repos with the lead first: its session gets the prompt.
func (t Task) RepoOrder() []string {
	out := slices.Clone(t.Repos)
	if i := slices.Index(out, t.Lead); i > 0 {
		out = append(append([]string{t.Lead}, out[:i]...), out[i+1:]...)
	}
	return out
}

// Tutor reports whether the task is a book goal or a goal's plan: it keeps its own files in its folder.
func (t Task) Tutor() bool { return t.Kind == "goal" || t.Kind == "plan" }

// FileName is <id>-<slug>.md.
func (t Task) FileName() string { return strings.ToLower(t.ID) + "-" + Slug(t.Title) + ".md" }

// SessionName is the Claude session name for run n.
func (t Task) SessionName(run int) string {
	return fmt.Sprintf("%s-%s-r%d", t.ID, Slug(t.Title), run)
}

// Store is a folder of task files.
type Store struct{ Dir string }

// Broken is a file that could not be read.
type Broken struct {
	Path string
	Err  error
}

// List returns all good tasks sorted by id number, plus the broken files.
func (s Store) List() ([]Task, []Broken, error) {
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var tasks []Task
	var bad []Broken
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		p := filepath.Join(s.Dir, e.Name())
		data, err := os.ReadFile(p)
		if err == nil {
			var t Task
			if t, err = Parse(data); err == nil {
				if t.Deleted == "" {
					t.Path = p
					tasks = append(tasks, t)
				}
				continue
			}
		}
		bad = append(bad, Broken{p, err})
	}
	sort.Slice(tasks, func(i, j int) bool { return num(tasks[i].ID) < num(tasks[j].ID) })
	return tasks, bad, nil
}

func num(id string) int { n, _ := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(id), "T")); return n }

// Get finds a task by id (case-insensitive, "T12" or "12").
func (s Store) Get(id string) (Task, error) {
	want := num(id)
	tasks, _, err := s.List()
	if err != nil {
		return Task{}, err
	}
	for _, t := range tasks {
		if num(t.ID) == want && want > 0 {
			return t, nil
		}
	}
	return Task{}, fmt.Errorf("no task %q in %s", id, s.Dir)
}

// NextID is T + highest number + 1. Broken and deleted tasks count too, so ids are never reused.
func (s Store) NextID() string {
	max := 0
	if data, err := os.ReadFile(s.lastIDPath()); err == nil {
		max = num(strings.TrimSpace(string(data)))
	}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		name := strings.ToUpper(e.Name())
		if strings.HasPrefix(name, "T") {
			digits := name[1:]
			end := 0
			for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
				end++
			}
			if n, _ := strconv.Atoi(digits[:end]); n > max {
				max = n
			}
		}
	}
	return "T" + strconv.Itoa(max+1)
}

// lastIDPath keeps the highest id ever deleted: Discord threads and reports are keyed by id.
func (s Store) lastIDPath() string { return filepath.Join(s.Dir, ".last-id") }

// Save writes the task. It assigns an id to a new task and renames the file if the title changed.
func (s Store) Save(t *Task) error {
	if t.ID == "" {
		t.ID = s.NextID()
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := t.Marshal()
	if err != nil {
		return err
	}
	path := filepath.Join(s.Dir, t.FileName())
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if t.Path != "" && t.Path != path {
		os.Remove(t.Path)
	}
	t.Path = path
	return nil
}

// Delete removes the task file and its runs file for good. Its id is never given out again.
func (s Store) Delete(t Task) error {
	if err := os.WriteFile(s.lastIDPath(), fmt.Appendf(nil, "T%d\n", num(s.NextID())-1), 0o644); err != nil {
		return err
	}
	if err := os.Remove(s.RunsPath(t.ID)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(t.Path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RunsPath is the runs file of a task: T12.runs.jsonl.
func (s Store) RunsPath(id string) string {
	return filepath.Join(s.Dir, strings.ToUpper(id)+".runs.jsonl")
}
