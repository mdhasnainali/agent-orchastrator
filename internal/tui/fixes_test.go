package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/task"
)

func sized(w, h int) *App {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return a
}

// With no task on screen (a filter that matches nothing), no key may act on a hidden task.
func TestEmptyListKeysDoNothing(t *testing.T) {
	a := sized(120, 30)
	press(a, "3", "/", "z", "z", "z", "enter")
	before := a.tasks[0].Status
	press(a, "r", "d", "e", "c", "D")
	if a.toast != "" || a.tasks[0].Status != before || a.mode != mMain || a.overlay != oNone {
		t.Errorf("toast=%q status=%q mode=%v overlay=%v", a.toast, a.tasks[0].Status, a.mode, a.overlay)
	}
}

// Watch and the form go back to the page they were opened from; the one-pane list always moves.
func TestBackGoesWhereYouCameFrom(t *testing.T) {
	a := sized(80, 24)
	press(a, "3", "enter", "w", "esc")
	if a.mode != mDetail {
		t.Errorf("esc in watch: mode=%v, want the task page", a.mode)
	}
	press(a, "e", "esc")
	if a.mode != mDetail {
		t.Errorf("esc in the form: mode=%v, want the task page", a.mode)
	}
	a.mode, a.sessFoc = mMain, true // what a resize from the two-pane layout leaves
	press(a, "j")
	if a.taskCur != 1 {
		t.Errorf("the one-pane list must move, taskCur=%d", a.taskCur)
	}
	b := sized(130, 34)
	press(b, "enter", "esc") // a card on the Home board, then back
	if b.tab != tabHome || b.mode != mMain {
		t.Errorf("esc on a page opened from Home: tab=%d mode=%v", b.tab, b.mode)
	}
}

// A one-time task is planned while its time is ahead, and says so when the time passed with no run.
func TestOnceTaskIsUpcomingThenMissed(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)
	none := func(string) []task.Run { return nil }
	s := Build([]task.Task{{ID: "T1", Title: "once", At: "2026-12-15T09:00", Enabled: true}}, none, nil, now)
	if v := s.Tasks[0]; !v.Scheduled || v.Schedule != "once, Dec 15 09:00" || v.Next == "" || len(s.Rows) != 1 || s.Next == "" {
		t.Errorf("planned: %+v rows=%d next=%q", v, len(s.Rows), s.Next)
	}
	s = Build([]task.Task{{ID: "T1", Title: "once", At: "2026-12-13T09:00", Enabled: true}}, none, nil, now)
	if v := s.Tasks[0]; v.Scheduled || !strings.HasSuffix(v.Schedule, "missed") {
		t.Errorf("missed: scheduled=%v schedule=%q", v.Scheduled, v.Schedule)
	}
}

// A reload moves positions. The selection follows its session, and a page whose task is gone closes.
func TestReloadKeepsSelectionAndClosesGonePages(t *testing.T) {
	a := sized(130, 34)
	press(a, "3", "enter", "down") // T12, run 2
	tasks := slices.Clone(a.tasks)
	tasks[0].Sessions = append([]Sess{{Run: 4, Short: "new"}}, tasks[0].Sessions...)
	a.apply(loadedMsg{snap: Snapshot{Tasks: tasks}, daemon: true})
	if tk, s, _ := a.current(); a.tasks[tk].Sessions[s].Run != 2 {
		t.Errorf("a new run must not move the selection, run=%d", a.tasks[tk].Sessions[s].Run)
	}
	a.taskCur = 5
	press(a, "P")
	a.apply(loadedMsg{snap: Snapshot{Tasks: a.tasks[:1]}, daemon: true})
	if a.render(); a.mode != mMain || a.fail == "" {
		t.Errorf("the page of a task that is gone must close, mode=%v fail=%q", a.mode, a.fail)
	}
}

// An error you dismissed stays away until it changes. A failed load keeps the tasks on screen.
func TestDismissedLoadErrorStaysHidden(t *testing.T) {
	a := sized(130, 34)
	a.loaded = true
	a.apply(loadedMsg{err: errors.New("boom")})
	press(a, "v", "esc") // the list view, where esc only dismisses
	a.apply(loadedMsg{err: errors.New("boom")})
	if a.banner != 0 || len(a.tasks) == 0 {
		t.Errorf("banner=%d tasks=%d", a.banner, len(a.tasks))
	}
	if a.apply(loadedMsg{err: errors.New("other")}); a.banner != 2 {
		t.Error("a new error must show")
	}
}

// The palette runs the action you pick. Help shows every key, with scrolling on a short window.
func TestPaletteRunsAndHelpScrolls(t *testing.T) {
	a := sized(80, 24)
	press(a, "ctrl+p", "G", "o", " ", "t", "o", " ", "T", "enter")
	if a.tab != tabTasks || a.overlay != oNone {
		t.Errorf("the palette must open Tasks, tab=%d", a.tab)
	}
	b := sized(60, 16)
	press(b, "?")
	seen := ""
	for i := 0; i < 60; i++ {
		seen += ansi.Strip(b.render())
		press(b, "down")
	}
	for _, x := range b.actions() {
		if !strings.Contains(seen, x.Name) {
			t.Errorf("help never shows %q", x.Name)
		}
	}
}

// The filter is shown on the board too, and the header keeps the scheduler state on a narrow window.
func TestBoardShowsFilterAndHeaderFits(t *testing.T) {
	a := sized(80, 24)
	press(a, "/", "f", "l")
	out := ansi.Strip(a.render())
	if !strings.Contains(out, "/ fl") || !strings.Contains(out, "keep the filter") {
		t.Errorf("the board must show the filter and its keys:\n%s", out)
	}
	if head := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(head, "daemon ●") {
		t.Errorf("header cut: %q", head)
	}
}
