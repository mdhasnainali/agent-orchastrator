package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Board rules: repeating tasks stay off; Working puts "needs you" first; To do marks planned and already-run tasks;
// t, d and enter act on the selected card. See docs/07-user-manual.md, Home.

func boardIDs(a *App) (cols [nCols][]string) {
	for c, ids := range a.boardCols() {
		for _, i := range ids {
			cols[c] = append(cols[c], a.tasks[i].ID)
		}
	}
	return cols
}

func TestBoardColumns(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	got := boardIDs(a)
	want := [nCols]string{"T23 T25", "T12 T21 T14", "T24 T18 T26", "T09"}
	for c := range got {
		if strings.Join(got[c], " ") != want[c] {
			t.Errorf("%s = %v, want %s", colNames[c], got[c], want[c])
		}
	}
	out := ansi.Strip(a.render())
	for _, s := range []string{"To do  2", "Review  3", "◆ ", "ran 1× · sent back", "▲ needs you", "✗ failed", "T23 · previa-api", "T12 · previa-api · 3 runs", "▶ Write release notes"} {
		if !strings.Contains(out, s) {
			t.Errorf("the board misses %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "Morning brief") || strings.Contains(out, "Backup check") {
		t.Error("repeating tasks must stay off the board")
	}
}

func TestBoardMovesCards(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "l", "l") // Review: T24 is first
	press(a, "t")
	if got := boardIDs(a); strings.Join(got[colTodo], " ") != "T23 T24 T25" {
		t.Errorf("t must move T24 to To do: %v", got)
	}
	press(a, "h", "h", "j", "d")                                          // To do, second card: T24
	if got := boardIDs(a); strings.Join(got[colDone], " ") != "T09 T24" { // newest run first
		t.Errorf("d must move T24 to Done: %v", got)
	}
	press(a, "l", "l", "l", "j", "d") // Done, second card: T24 ran once, so d takes it to Review
	if got := boardIDs(a); strings.Join(got[colReview], " ") != "T24 T18 T26" {
		t.Errorf("d on a done task that ran must move it to Review: %v", got)
	}
	press(a, "h", "k", "enter") // the cursor stays in Done; go to Review, first card
	if tk, _, _ := a.current(); a.tab != tabTasks || a.mode != mDetail || a.tasks[tk].ID != "T24" {
		t.Errorf("enter must open T24's page: tab=%d mode=%v", a.tab, a.mode)
	}
}

func TestTweakBox(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "c")
	if a.mode != mMain || !strings.Contains(a.toast, "Run T23 first") {
		t.Fatalf("a task that never ran has nothing to tweak: mode=%v toast=%q", a.mode, a.toast)
	}
	press(a, "l", "c") // T12: one session, run 3, needs you
	if a.mode != mTweak || len(a.tw.rows) != 1 || a.tw.rows[0].way != waySkip || !a.tw.at(tfPrompt) {
		t.Fatal("c must open the box on the prompt, with the busy session on Skip")
	}
	press(a, "tab", "enter") // Send
	if a.tw == nil || !strings.Contains(a.tw.err, "Write the new prompt") {
		t.Fatal("an empty prompt must not be sent")
	}
	typeInto(a, "add a test")
	press(a, "tab", "enter")
	if a.tw == nil || !strings.Contains(a.tw.err, "Every session says Skip") || a.tw.cur != 0 {
		t.Fatal("all Skip must not be sent; the cursor goes to the sessions")
	}
	press(a, "h", "h", "tab", "tab", "enter") // Continue
	if a.tw == nil || !strings.Contains(a.tw.err, "still working") {
		t.Fatal("continue on a live run must be refused, and the text kept")
	}
	press(a, "l", "tab", "tab", "enter") // New
	if a.mode != mMain || a.toast != "Demo: prompt v3 · session (new) gets the prompt" {
		t.Errorf("mode=%v toast=%q", a.mode, a.toast)
	}
	press(a, "c")
	typeInto(a, "x")
	press(a, "esc")
	if a.mode != mTweak {
		t.Error("esc with text must ask first")
	}
	press(a, "esc")
	if a.mode != mMain || a.tw != nil {
		t.Error("a second esc must close the box")
	}
}

// A task with two repos lists both sessions with their context use. Each gets Continue, New or Skip,
// one of them gets the prompt, and the other waits for its message.
func TestTweakBoxRepos(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "l", "l", "j", "j", "c") // Review, third card: T26 in project abc
	if a.mode != mTweak || len(a.tw.rows) != 2 || a.tw.lead != 0 {
		t.Fatalf("the box must list one row per repo, the lead repo be first: %+v", a.tw)
	}
	out := ansi.Strip(a.render())
	for _, s := range []string{"be ", "fe ", "ctx 62%", "ctx 12%", "Continue", "New", "Skip", "← prompt", "Prompt to",
		"be (continue) gets the prompt; fe (continue) waits for its message", "[ Send ]", "[ Cancel ]"} {
		if !strings.Contains(out, s) {
			t.Errorf("the box misses %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "Fork") {
		t.Error("fork is not a way of a tweak")
	}
	typeInto(a, "show the error under the field")
	press(a, "shift+tab", "l") // Prompt to: fe
	press(a, "shift+tab", "l") // fe: New
	press(a, "tab", "tab", "tab", "enter")
	if a.toast != "Demo: prompt v2 · fe (new) gets the prompt; be (continue) waits for its message" {
		t.Errorf("toast = %q", a.toast)
	}

	press(a, "c")
	typeInto(a, "x")
	press(a, "shift+tab", "shift+tab", "shift+tab", "l", "l") // be: Skip, and be still gets the prompt
	press(a, "tab", "tab", "tab", "tab", "enter")
	if a.tw == nil || !strings.Contains(a.tw.err, "The prompt goes to be, but be is on Skip") || !a.tw.at(tfLead) {
		t.Fatalf("the prompt cannot go to a skipped session: %+v", a.tw)
	}
	press(a, "l", "tab", "tab", "enter") // Prompt to: fe; be stays skipped
	if a.toast != "Demo: prompt v2 · fe (continue) gets the prompt" {
		t.Errorf("toast = %q", a.toast)
	}
}

func TestPromptHistory(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "l", "P") // T12
	out := ansi.Strip(a.render())
	for _, s := range []string{"Prompts · T12 · Fix flaky test · 2 versions", "v1 · task prompt", "fails about one run in ten", "v2 · run 3 · continue · Today 14:32", "zero delay"} {
		if !strings.Contains(out, s) {
			t.Errorf("the prompts page misses %q:\n%s", s, out)
		}
	}
	press(a, "esc")
	if a.mode != mMain || !a.onBoard() {
		t.Error("esc must go back to the board")
	}
}

// After a reload re-sorts the lists, the Board and Home cursors stay on the same task.
func TestReloadKeepsBoardAndHomeSelection(t *testing.T) {
	a := New(true)
	soon, later := time.Now().Add(time.Hour), time.Now().Add(2*time.Hour)
	a.tasks = []Task{{ID: "T1", Status: "todo", NextAt: soon}, {ID: "T2", Status: "todo", NextAt: later}}
	a.rows = []Row{{Section: "UPCOMING", Task: 0, Sess: -1}, {Section: "UPCOMING", Task: 1, Sess: -1}}
	a.boardCol, a.boardRow, a.homeCur = colTodo, 1, 1 // both on T2
	restore := a.hold()
	a.tasks[0].NextAt, a.tasks[1].NextAt = later, soon // T2 is now first
	a.rows = []Row{{Section: "UPCOMING", Task: 1, Sess: -1}, {Section: "UPCOMING", Task: 0, Sess: -1}}
	restore()
	if t2, ok := a.boardTask(); !ok || a.tasks[t2].ID != "T2" {
		t.Errorf("the board cursor must stay on T2, row %d", a.boardRow)
	}
	if r := a.visibleRows()[a.homeCur]; a.tasks[r.Task].ID != "T2" {
		t.Errorf("the Home cursor must stay on T2, row %d", a.homeCur)
	}
}
