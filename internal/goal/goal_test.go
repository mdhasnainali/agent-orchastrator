// Goal folders are made once and kept, schedules follow --every, and notifications show the newest LOG.md line.
package goal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orch/internal/task"
)

func TestSchedule(t *testing.T) {
	friday := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for every, want := range map[int]string{1: "30 8 * * *", 7: "30 8 * * 5", 2: "30 8 */2 * *"} {
		if got, err := Schedule(every, "08:30", friday); err != nil || got != want {
			t.Errorf("every %d: got %q, %v; want %q", every, got, err, want)
		}
	}
	if _, err := Schedule(0, "08:30", friday); err == nil {
		t.Error("every 0 should fail")
	}
	if _, err := Schedule(1, "8am", friday); err == nil {
		t.Error("a bad time should fail")
	}
}

func TestNewKeepsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "book")
	pdf := filepath.Join(t.TempDir(), "in.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644)
	if err := New(dir, "", "Clean Code", 1, ""); err == nil {
		t.Fatal("a folder with no book.pdf and no --pdf should fail")
	}
	if err := New(dir, pdf, "Clean Code", 2, ""); err != nil {
		t.Fatal(err)
	}
	goalFile, _ := os.ReadFile(filepath.Join(dir, "GOAL.md"))
	if !strings.Contains(string(goalFile), "# Clean Code") || !strings.Contains(string(goalFile), "every: 2 day(s)") {
		t.Errorf("GOAL.md:\n%s", goalFile)
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("mine"), 0o644)
	if err := New(dir, "", "Clean Code", 1, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "GOAL.md")); string(b) != "mine" {
		t.Errorf("GOAL.md was overwritten: %q", b)
	}
}

func TestBody(t *testing.T) {
	dir := t.TempDir()
	goalTask := task.Task{Title: "Clean Code", Kind: "goal", Dir: dir}
	started := time.Now().Add(-time.Minute)
	run := task.Run{Run: 3, At: started.Format(time.RFC3339)}
	if got := Body(goalTask, run, "is ready"); got != "Clean Code run 3 is ready" {
		t.Errorf("no LOG.md: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "LOG.md"), []byte("2026-12-18 · 01 · attempt 1 · 60% · FAIL\n2026-12-19 · 01 · attempt 2 · 85% · PASS\n\n"), 0o644)
	if got := Body(goalTask, run, "is ready"); got != "Clean Code: 2026-12-19 · 01 · attempt 2 · 85% · PASS" {
		t.Errorf("with LOG.md: %q", got)
	}
	run.At = time.Now().Add(time.Hour).Format(time.RFC3339) // LOG.md is older than the run
	if got := Body(goalTask, run, "is ready"); got != "Clean Code run 3 is ready" {
		t.Errorf("old LOG.md: %q", got)
	}
}

func TestReadState(t *testing.T) {
	dir := t.TempDir()
	if st := Read(dir); st.Planned || st.Word() != "no plan yet" {
		t.Fatalf("empty folder: %+v", st)
	}
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("# Plan\n- [x] 01 Intro · pages 1-20\n- [ ] 02 Names · pages 21-40\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "progress.md"), []byte("---\npart: 02 Names\nstatus: failed\nattempt: 2\nlast_score: 65\nlast_date: 2026-12-19\n---\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "LOG.md"), []byte("2026-12-18 · 01 · attempt 1 · 90% · PASS\n\n2026-12-19 · 02 · attempt 1 · 65% · FAIL\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte(fmt.Sprintf(goalFile, "Book", 1, "notes")), 0o644)
	st := Read(dir)
	if len(st.Parts) != 2 || st.Passed != 1 || st.Part != "02 Names" || st.Status != "failed" || st.Score != "65" || st.Attempt != "2" {
		t.Fatalf("state: %+v", st)
	}
	if len(st.Log) != 2 || len(st.Rules) != 5 || st.Word() != "failed" {
		t.Fatalf("log %v rules %v word %q", st.Log, st.Rules, st.Word())
	}
}

func TestDescribe(t *testing.T) {
	for cron, want := range map[string]string{"0 8 * * *": "every day at 08:00", "30 7 * * 6": "every week on Sat at 07:30",
		"5 9 */3 * *": "every 3 days at 09:05", "0 8 1 * *": "0 8 1 * *"} {
		if got := Describe(cron); got != want {
			t.Errorf("%s: %q, want %q", cron, got, want)
		}
	}
}

func TestNotes(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "parts", "03-functions")
	os.MkdirAll(part, 0o755)
	for name, text := range map[string]string{
		"PLAN.md": "- [ ] 03", "LOG.md": "x",
		"parts/03-functions/lesson.md":            "# Lesson",
		"parts/03-functions/quiz-2026-12-19-1.md": "# Quiz\nScore: 65% · FAIL\n",
		"parts/03-functions/quiz-2026-12-20-2.md": "# Quiz\n**Score: 85 %** PASS\n",
		"parts/03-functions/weak-points.md":       "x",
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	var got []string
	for _, n := range Notes(dir) {
		got = append(got, fmt.Sprintf("%s|%s|%s|%s", n.Part, n.Label, n.Score, n.Pass))
	}
	want := []string{"|Plan||", "|Results||", "03-functions|Lesson||", "03-functions|Quiz 2026-12-19 · try 1|65%|FAIL",
		"03-functions|Quiz 2026-12-20 · try 2|85%|PASS", "03-functions|Weak points||"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Instructions go under the tutor notes of a new GOAL.md, and are added once to an existing one.
func TestNewWritesNotes(t *testing.T) {
	dir, pdf := t.TempDir(), filepath.Join(t.TempDir(), "b.pdf")
	os.WriteFile(pdf, []byte("%PDF"), 0o644)
	if err := New(dir, pdf, "DDIA", 1, "Skip chapter 1."); err != nil {
		t.Fatal(err)
	}
	New(dir, "", "DDIA", 1, "Focus on replication.")
	New(dir, "", "DDIA", 1, "Focus on replication.")
	data, _ := os.ReadFile(filepath.Join(dir, "GOAL.md"))
	text := string(data)
	if !strings.Contains(text, "## Notes for the tutor\n\nSkip chapter 1.") || strings.Count(text, "Focus on replication.") != 1 || strings.Contains(text, "Write here what") {
		t.Fatalf("GOAL.md:\n%s", text)
	}
}
