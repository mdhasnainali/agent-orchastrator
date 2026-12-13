// Package vault reads tasks and learning tracks from an Obsidian vault.
// It writes only single lines, with a temp file and a rename, and only when you ask.
package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DailyDir  = "00 Home/09 Journal/Daily Notes"
	TracksDir = "00 Home/08 Life Planning/Tracks"
	planHead  = "## 🎯 Plan"
	lookback  = 14 // days of daily notes to read
)

var (
	taskLine = regexp.MustCompile(`^(\s*)- \[( |x)\] (.*)$`)
	dueMark  = regexp.MustCompile(`📅\s*(\d{4}-\d{2}-\d{2})`)
)

// Item is one task line.
type Item struct {
	Text string // the line text after the checkbox
	Due  time.Time
	File string // absolute path
	Line int    // 0-based line index
	Done bool
}

// Track is a learning track note.
type Track struct {
	Name  string // file name without .md
	State string // active | parked | done
	Next  string
	Path  string
}

// Tracks reads Tracks/*.md front matter.
func Tracks(root string) []Track {
	files, _ := filepath.Glob(filepath.Join(root, TracksDir, "*.md"))
	var out []Track
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || !strings.HasPrefix(string(data), "---\n") {
			continue
		}
		front, _, ok := strings.Cut(string(data)[4:], "\n---")
		if !ok {
			continue
		}
		var fm struct {
			Track string `yaml:"track"`
			Next  string `yaml:"next"`
		}
		if yaml.Unmarshal([]byte(front), &fm) != nil || fm.Track == "" {
			continue
		}
		out = append(out, Track{Name: strings.TrimSuffix(filepath.Base(f), ".md"), State: fm.Track, Next: fm.Next, Path: f})
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].State == "active") != (out[j].State == "active") {
			return out[i].State == "active"
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func parseItems(file string) []Item {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var items []Item
	for i, line := range strings.Split(string(data), "\n") {
		m := taskLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		it := Item{Text: m[3], File: file, Line: i, Done: m[2] == "x"}
		if d := dueMark.FindStringSubmatch(m[3]); d != nil {
			it.Due, _ = time.ParseInLocation("2006-01-02", d[1], time.Local)
		}
		items = append(items, it)
	}
	return items
}

// Items returns task lines from the last two weeks of daily notes and from the Tracks notes.
func Items(root string, now time.Time) []Item {
	var out []Item
	for d := 0; d <= lookback; d++ {
		out = append(out, parseItems(filepath.Join(root, DailyDir, now.AddDate(0, 0, -d).Format("2006-01-02")+".md"))...)
	}
	files, _ := filepath.Glob(filepath.Join(root, TracksDir, "*.md"))
	for _, f := range files {
		out = append(out, parseItems(f)...)
	}
	return out
}

// Open keeps unticked items. Dated keeps items with a due date.
func Open(items []Item) (out []Item) {
	for _, it := range items {
		if !it.Done {
			out = append(out, it)
		}
	}
	return
}

// Warnings are soft rules. They never block anything.
func Warnings(root string, now time.Time) []string {
	var w []string
	today := parseItems(filepath.Join(root, DailyDir, now.Format("2006-01-02")+".md"))
	if n := len(Open(today)); n > 3 {
		w = append(w, fmt.Sprintf("%d personal items today. Your rule is at most 3.", n))
	}
	active := 0
	for _, t := range Tracks(root) {
		if t.State == "active" {
			active++
		}
	}
	if active > 2 {
		w = append(w, fmt.Sprintf("%d active tracks. Your rule is at most 2: to add one, park one.", active))
	}
	return w
}

// writeLines replaces a file with a temp file and a rename.
func writeLines(path string, lines []string) error {
	tmp := path + ".orch.tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddPersonal appends one task line at the end of the Plan section of today's note.
func AddPersonal(root, text string, due, now time.Time) error {
	path := filepath.Join(root, DailyDir, now.Format("2006-01-02")+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("today's note does not exist: %s", path)
	}
	line := "- [ ] " + text + " #task"
	if !due.IsZero() {
		line += " 📅 " + due.Format("2006-01-02")
	}
	lines := strings.Split(string(data), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == planHead {
			start = i
			break
		}
	}
	if start < 0 {
		return errors.New("today's note has no \"" + planHead + "\" section")
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	lines = append(lines[:end], append([]string{line}, lines[end:]...)...)
	return writeLines(path, lines)
}

// Tick marks one open task line as done and adds the ✅ date (Tasks plugin format).
// It checks that the line still holds the text you saw.
func Tick(it Item, now time.Time) error {
	data, err := os.ReadFile(it.File)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	if it.Line >= len(lines) {
		return errors.New("the note changed; reload and try again")
	}
	m := taskLine.FindStringSubmatch(lines[it.Line])
	if m == nil || m[2] != " " || m[3] != it.Text {
		return errors.New("the note changed; reload and try again")
	}
	lines[it.Line] = m[1] + "- [x] " + m[3] + " ✅ " + now.Format("2006-01-02")
	return writeLines(it.File, lines)
}
