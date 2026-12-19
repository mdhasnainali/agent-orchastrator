// Goal folders are made once and kept, schedules follow --every, and notifications show the newest LOG.md line.
package goal

import (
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
	if err := New(dir, "", "Clean Code", 1); err == nil {
		t.Fatal("a folder with no book.pdf and no --pdf should fail")
	}
	if err := New(dir, pdf, "Clean Code", 2); err != nil {
		t.Fatal(err)
	}
	goalFile, _ := os.ReadFile(filepath.Join(dir, "GOAL.md"))
	if !strings.Contains(string(goalFile), "# Clean Code") || !strings.Contains(string(goalFile), "every: 2 day(s)") {
		t.Errorf("GOAL.md:\n%s", goalFile)
	}
	os.WriteFile(filepath.Join(dir, "GOAL.md"), []byte("mine"), 0o644)
	if err := New(dir, "", "Clean Code", 1); err != nil {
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
