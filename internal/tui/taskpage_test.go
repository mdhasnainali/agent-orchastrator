package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/transcript"
	"orch/internal/tui/ui"
)

// Enter on a task opens its page: usage, models, context and the session table. Enter there attaches, x stops, esc goes back.
func TestTaskPageShowsUsageAndKeys(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 130, Height: 34})
	press(a, "3")
	for i, n := range a.visibleTasks() {
		if a.tasks[n].ID == "T09" {
			a.taskCur = i
		}
	}
	press(a, "enter")
	if a.mode != mDetail || !a.sessFoc {
		t.Fatalf("enter must open the task page, mode=%v", a.mode)
	}
	out := ansi.Strip(a.render())
	for _, want := range []string{"Usage", "Sonnet 5.5", "Opus 5.5", "cache ", "Context", "74%", "TOKENS", "CTX", "Last reply", "a attach", "x stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("the task page misses %q:\n%s", want, out)
		}
	}
	press(a, "down")
	if a.sessCur != 1 || !strings.Contains(ansi.Strip(a.render()), "Run 1") {
		t.Errorf("down must pick the next session and show its facts, sessCur=%d", a.sessCur)
	}
	press(a, "enter")
	if a.toast != "" || a.mode != mDetail {
		t.Errorf("enter on the page must not attach, toast=%q", a.toast)
	}
	press(a, "a")
	if !strings.Contains(a.toast, "would attach to T09 r1") {
		t.Errorf("a attaches to the selected session, toast=%q", a.toast)
	}
	press(a, "esc")
	if a.mode != mMain || a.sessFoc {
		t.Errorf("esc goes back to the list, mode=%v", a.mode)
	}
}

// Enter on a Home row opens the task page on that session. It does not attach.
func TestHomeEnterOpensTaskPage(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 130, Height: 34})
	press(a, "v", "enter") // the list view; the first row: T12 run 3 needs you
	if a.tab != tabTasks || a.mode != mDetail || a.toast != "" {
		t.Fatalf("tab=%d mode=%v toast=%q", a.tab, a.mode, a.toast)
	}
	if tk, s, ok := a.current(); !ok || a.tasks[tk].ID != "T12" || a.tasks[tk].Sessions[s].Run != 3 {
		t.Errorf("the page must show T12 r3")
	}
	press(a, "1", "a") // Home keeps the list view
	if !strings.Contains(a.toast, "would attach to T12 r3") {
		t.Errorf("a on Home attaches, toast=%q", a.toast)
	}
}

func TestTaskPageStopAsksFirst(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	press(a, "3")
	for i, n := range a.visibleTasks() {
		if a.tasks[n].ID == "T14" { // working
			a.taskCur = i
		}
	}
	press(a, "enter", "x")
	if a.overlay != oConfirm {
		t.Fatal("x on a live session asks before it stops")
	}
	press(a, "n")
	if a.overlay != oNone || a.mode != mDetail {
		t.Error("n keeps the page open")
	}
}

// The Home pane of a finished session shows its numbers and last reply, not the raw screen text of claude logs.
func TestHomePreviewOfFinishedSession(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	press(a, "v")
	for i, r := range a.visibleRows() {
		if r.Section == "RECENT" && a.tasks[r.Task].ID == "T09" {
			a.homeCur = i
		}
	}
	out := ansi.Strip(a.render())
	for _, want := range []string{"T09 · run 2 · result", "Tokens", "Last reply", "tests pass. The branch is ready"} {
		if !strings.Contains(out, want) {
			t.Errorf("the pane misses %q:\n%s", want, out)
		}
	}
}

func TestFormatHelpers(t *testing.T) {
	for n, want := range map[int]string{950: "950", 1500: "1.5k", 118_000: "118k", 1_400_000: "1.4M"} {
		if got := tokens(n); got != want {
			t.Errorf("tokens(%d) = %q, want %q", n, got, want)
		}
	}
	if got := span(2*3600e9 + 41*60e9); got != "2h 41m" {
		t.Errorf("span = %q", got)
	}
}

// A live session is read from its file once, and a session with no file is not read again.
func TestLiveUsageIsReadFromTheSessionFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "-p"), 0o755)
	os.WriteFile(filepath.Join(dir, "-p", "sess-1.jsonl"), []byte(
		`{"type":"assistant","timestamp":"2026-12-13T10:00:05Z","message":{"id":"m1","model":"claude-sonnet-5-5","content":[{"type":"text","text":"Finished the job."}],"usage":{"input_tokens":3,"output_tokens":50,"cache_read_input_tokens":90000,"cache_creation_input_tokens":10000}}}`+"\n"), 0o644)
	reader := transcript.NewReader()
	reader.Dir = dir
	a := NewLive(Live{Usage: reader})
	a.Update(tea.WindowSizeMsg{Width: 130, Height: 34})
	a.tasks = []Task{{ID: "T1", Title: "Job", Count: 2, Sessions: []Sess{
		{Run: 2, Session: "sess-1", State: ui.Ready, When: "Today", Trigger: "manual"},
		{Run: 1, Session: "gone-2", State: ui.Ready, When: "Today", Trigger: "manual"}}}}
	a.tab = tabTasks
	cmd := a.fetchUsage(false)
	if cmd == nil {
		t.Fatal("a session with no usage must be read")
	}
	a.Update(cmd())
	if u, ok := a.usage["sess-1"]; !ok || u.Context != 100003 || a.nofile["gone-2"] != true {
		t.Fatalf("usage=%+v nofile=%v", a.usage, a.nofile)
	}
	if a.fetchUsage(false) != nil {
		t.Error("done sessions and sessions with no file are not read again")
	}
	out := ansi.Strip(a.render())
	for _, want := range []string{"Sonnet 5.5", "50%", "(1 of 2 have a file)", "Finished the job."} {
		if !strings.Contains(out, want) {
			t.Errorf("the page misses %q:\n%s", want, out)
		}
	}
}

// The footer total counts only today's sessions, and a continued run only once.
func TestTodayTokens(t *testing.T) {
	a := New(true)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	a.nowFn = func() time.Time { return now }
	use := &transcript.Usage{Input: 100, Output: 50}
	a.tasks = []Task{{ID: "T1", Sessions: []Sess{
		{Started: now.Add(-time.Hour), Use: use},
		{Started: now.Add(-2 * time.Hour), Use: use, Continued: true},
		{Started: now.Add(-24 * time.Hour), Use: use},
		{Started: now},
	}}}
	if n, ok := a.todayTokens(); !ok || n != 150 {
		t.Errorf("todayTokens = %d, %v; want 150, true", n, ok)
	}
	a.tasks = nil
	if _, ok := a.todayTokens(); ok {
		t.Error("no sessions must mean no total")
	}
}
