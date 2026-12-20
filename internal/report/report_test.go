// A finished run's summary and heads-up go to the task's report files once; goals are skipped.
package report

import (
	"os"
	"strings"
	"testing"

	"orch/internal/task"
)

const reply = `Done. The test is stable now.

## Summary
- Before: the test failed 1 run in 5 on a slow CI box.
- Now: it waits for the server, so it passes every time.

## Corner cases
- A server that never starts still fails after 30 s.

## Heads up
- The wait adds 2 s to the test suite.
- I did not run it on macOS.`

func TestParse(t *testing.T) {
	s, c, h := Parse(reply)
	if !strings.HasPrefix(s, "- Before:") || strings.Contains(s, "Corner") || !strings.Contains(c, "30 s") || !strings.HasSuffix(h, "macOS.") {
		t.Fatalf("summary %q\ncorners %q\nheads %q", s, c, h)
	}
	if s, c, h := Parse("**Summary:** none here"); s != "" || c != "" || h != "" {
		t.Errorf("no headings: %q %q %q", s, c, h)
	}
}

func TestRecordOnce(t *testing.T) {
	dir := t.TempDir()
	tk := task.Task{ID: "T3", Title: "Fix flaky"}
	run := task.Run{Run: 2, SessionID: "s1", At: "2026-12-20T10:00:00Z"}
	calls := 0
	get := func(string) string { calls++; return reply }
	for i := 0; i < 2; i++ {
		if err := Record(dir, tk, run, get); err != nil {
			t.Fatal(err)
		}
	}
	reportFile, headsFile := Paths(dir, "T3")
	data, _ := os.ReadFile(reportFile)
	heads, _ := os.ReadFile(headsFile)
	if calls != 1 || strings.Count(string(data), "## Run 2") != 1 || !strings.Contains(string(data), "### Summary") || !strings.Contains(string(data), "never starts") || !strings.Contains(string(heads), "2 s to the test suite") {
		t.Fatalf("calls=%d\nreport:\n%s\nheads:\n%s", calls, data, heads)
	}
	if Record(dir, task.Task{ID: "T4", Kind: "goal"}, run, get); calls != 1 {
		t.Error("goals have their own files: no report")
	}
}
