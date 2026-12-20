package goal

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// State is what a goal folder says about your progress. Claude writes these files, so every field is
// read loosely: a missing or odd file leaves its fields empty.
type State struct {
	Planned  bool   // PLAN.md exists
	Parts    []Part // the checklist of PLAN.md
	Passed   int
	Part     string // progress.md: the current part
	Status   string // reading | quiz | passed | failed
	Attempt  string
	Score    string // last_score
	LastDate string
	Rules    []string // the "- Key: value" lines of GOAL.md
	Log      []string // LOG.md, newest last
}

// Part is one line of PLAN.md.
type Part struct {
	Done bool
	Text string
}

// Read reads the goal folder dir.
func Read(dir string) State {
	var st State
	for _, line := range lines(filepath.Join(dir, "PLAN.md")) {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "- [x] "), strings.HasPrefix(t, "- [X] "):
			st.Parts, st.Passed = append(st.Parts, Part{true, t[6:]}), st.Passed+1
		case strings.HasPrefix(t, "- [ ] "):
			st.Parts = append(st.Parts, Part{false, t[6:]})
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "PLAN.md")); err == nil {
		st.Planned = true
	}
	front := frontMatter(filepath.Join(dir, "progress.md"))
	st.Part, st.Status, st.Attempt, st.Score, st.LastDate = front["part"], front["status"], front["attempt"], front["last_score"], front["last_date"]
	for _, line := range lines(filepath.Join(dir, "GOAL.md")) {
		if strings.HasPrefix(line, "- ") && strings.Contains(line, ":") {
			st.Rules = append(st.Rules, strings.TrimPrefix(line, "- "))
		}
	}
	for _, line := range lines(filepath.Join(dir, "LOG.md")) {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			st.Log = append(st.Log, t)
		}
	}
	return st
}

// Word is the one-word state for lists: the progress status, or what is missing before it.
func (st State) Word() string {
	switch {
	case !st.Planned:
		return "no plan yet"
	case len(st.Parts) > 0 && st.Passed == len(st.Parts):
		return "finished"
	case st.Status != "":
		return st.Status
	}
	return "planned"
}

func lines(file string) []string {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	return out
}

// frontMatter reads the YAML between the first two --- lines. Values come back as text.
func frontMatter(file string) map[string]string {
	out := map[string]string{}
	all := lines(file)
	if len(all) == 0 || strings.TrimSpace(all[0]) != "---" {
		return out
	}
	var block []string
	for _, l := range all[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		block = append(block, l)
	}
	raw := map[string]any{}
	if yaml.Unmarshal([]byte(strings.Join(block, "\n")), &raw) != nil {
		return out
	}
	for k, v := range raw {
		if v != nil {
			out[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return out
}

// Describe says a goal schedule in words: "every day at 08:00", "every 7 days at 08:00 (Sat)".
func Describe(schedule string) string {
	f := strings.Fields(schedule)
	if len(f) != 5 {
		return schedule
	}
	var minute, hour int
	if _, err := fmt.Sscanf(f[0]+" "+f[1], "%d %d", &minute, &hour); err != nil {
		return schedule
	}
	at := fmt.Sprintf("%02d:%02d", hour, minute)
	days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	var day int
	switch {
	case f[2] == "*" && f[3] == "*" && f[4] == "*":
		return "every day at " + at
	case f[2] == "*" && f[3] == "*" && len(f[4]) == 1 && f[4][0] >= '0' && f[4][0] <= '6':
		return "every week on " + days[f[4][0]-'0'] + " at " + at
	case f[3] == "*" && f[4] == "*":
		if _, err := fmt.Sscanf(f[2], "*/%d", &day); err == nil {
			return fmt.Sprintf("every %d days at %s", day, at)
		}
	}
	return schedule
}

// Note is one file of the goal folder that you can read in the app.
type Note struct {
	Part  string // the part folder, like "03-functions"; "" for the folder's own files
	Kind  string // plan | log | goal | lesson | quiz | weak | other
	Label string // what the list shows
	Path  string
	Score string // quiz: "65%"
	Pass  string // quiz: PASS, FAIL or ""
}

var scoreMark = regexp.MustCompile(`(\d{1,3}(?:\.\d+)?)\s*%`)

// Notes lists the files of a goal: PLAN.md, LOG.md and GOAL.md, then each part's lesson, quizzes (oldest
// first) and weak points.
func Notes(dir string) []Note {
	var out []Note
	for _, f := range []struct{ file, kind, label string }{{"PLAN.md", "plan", "Plan"}, {"LOG.md", "log", "Results"}, {"GOAL.md", "goal", "Rules"}} {
		if p := filepath.Join(dir, f.file); fileExists(p) {
			out = append(out, Note{Kind: f.kind, Label: f.label, Path: p})
		}
	}
	parts, _ := os.ReadDir(filepath.Join(dir, "parts"))
	for _, part := range parts {
		if !part.IsDir() {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(dir, "parts", part.Name()))
		var lesson, quizzes, weak, other []Note
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".md") {
				continue
			}
			n := Note{Part: part.Name(), Path: filepath.Join(dir, "parts", part.Name(), name)}
			switch {
			case name == "lesson.md":
				n.Kind, n.Label = "lesson", "Lesson"
				lesson = append(lesson, n)
			case strings.HasPrefix(name, "quiz-"):
				n.Kind, n.Label = "quiz", quizLabel(name)
				n.Score, n.Pass = quizResult(n.Path)
				quizzes = append(quizzes, n)
			case strings.HasPrefix(name, "reteach-"):
				n.Kind, n.Label = "lesson", "Re-teach "+strings.TrimSuffix(strings.TrimPrefix(name, "reteach-"), ".md")
				lesson = append(lesson, n)
			case name == "weak-points.md":
				n.Kind, n.Label = "weak", "Weak points"
				weak = append(weak, n)
			default:
				n.Kind, n.Label = "other", strings.TrimSuffix(name, ".md")
				other = append(other, n)
			}
		}
		for _, group := range [][]Note{lesson, quizzes, weak, other} {
			out = append(out, group...)
		}
	}
	return out
}

// quizLabel turns quiz-2026-12-19-2.md into "Quiz 2026-12-19 · try 2".
func quizLabel(name string) string {
	rest := strings.TrimSuffix(strings.TrimPrefix(name, "quiz-"), ".md")
	if len(rest) > 11 && rest[10] == '-' {
		return "Quiz " + rest[:10] + " · try " + rest[11:]
	}
	return "Quiz " + rest
}

// quizResult finds the score and PASS or FAIL near the top of a quiz file.
func quizResult(file string) (score, pass string) {
	all := lines(file)
	for _, l := range all[:min(len(all), 15)] {
		upper := strings.ToUpper(l)
		if score == "" {
			if m := scoreMark.FindStringSubmatch(l); m != nil {
				score = m[1] + "%"
			}
		}
		switch {
		case pass != "":
		case strings.Contains(upper, "FAIL"):
			pass = "FAIL"
		case strings.Contains(upper, "PASS"):
			pass = "PASS"
		}
	}
	return score, pass
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }
