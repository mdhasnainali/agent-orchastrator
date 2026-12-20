package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/config"
	"orch/internal/runner"
	"orch/internal/task"
)

func formApp(t *testing.T) (*App, task.Store) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // no saved templates
	store := task.Store{Dir: t.TempDir()}
	cfg := config.Config{Models: []string{"sonnet"}, Projects: map[string]config.Project{"p": {Path: t.TempDir()}}}
	a := NewLive(Live{R: runner.Runner{Store: store, Cfg: cfg}})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return a, store
}

// goTo presses tab until the cursor is on id.
func goTo(t *testing.T, a *App, id string) {
	t.Helper()
	for i := 0; i < 40 && a.fs.cur != id; i++ {
		press(a, "tab")
	}
	if a.fs.cur != id {
		t.Fatalf("could not reach %s", id)
	}
}

func TestFormSavesATask(t *testing.T) {
	a, store := formApp(t)
	press(a, "n")
	if a.mode != mForm || a.fs.cur != "title" {
		t.Fatalf("form did not open on the title: mode=%v", a.mode)
	}
	press(a, "F", "i", "x", "tab", "D", "o", " ", "i", "t")
	goTo(t, a, idSave)
	cmd := a.formKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.mode != mMain || cmd == nil {
		t.Fatal("save must close the form and return a command")
	}
	cmd()
	tasks, _, _ := store.List()
	if len(tasks) != 1 || tasks[0].Title != "Fix" || tasks[0].Prompt != "Do it" || tasks[0].Project != "p" || !tasks[0].Isolate {
		t.Fatalf("saved %+v", tasks)
	}
}

func TestFormSaveShowsProblemAndStays(t *testing.T) {
	a, store := formApp(t)
	press(a, "n")
	goTo(t, a, idSave)
	a.formKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.mode != mForm || a.fs.err == "" {
		t.Fatalf("an empty form must not save: err=%q", a.fs.err)
	}
	if tasks, _, _ := store.List(); len(tasks) != 0 {
		t.Error("nothing may be written")
	}
}

func TestFormEscAndDiscard(t *testing.T) {
	a, _ := formApp(t)
	press(a, "n", "esc")
	if a.mode != mMain {
		t.Error("esc on an untouched form closes it")
	}
	press(a, "n", "x", "esc")
	if a.mode != mForm || !a.fs.armed {
		t.Fatal("esc with changes must ask first")
	}
	press(a, "y") // any other key keeps editing
	if a.fs.armed || a.mode != mForm {
		t.Error("another key cancels the question")
	}
	press(a, "esc", "esc")
	if a.mode != mMain || a.fs != nil {
		t.Error("esc twice discards")
	}
	press(a, "n", "x", "ctrl+c")
	if a.mode != mForm || !a.fs.armed {
		t.Error("ctrl+c in the form acts like esc and must not quit the app")
	}
}

func TestFormChoicesShowAndHideFields(t *testing.T) {
	a, _ := formApp(t)
	press(a, "n")
	goTo(t, a, "when")
	press(a, "right", "right", "right") // Save only -> Run now -> Once -> Repeat
	if _, ok := a.fs.field("clock"); !ok {
		t.Fatal("Repeat shows the time field")
	}
	if a.fs.f.Build().Schedule != "30 7 * * *" {
		t.Errorf("schedule = %q", a.fs.f.Build().Schedule)
	}
	press(a, "left", "left")
	if _, ok := a.fs.field("clock"); ok {
		t.Error("Run now hides the time field")
	}
	if got := a.render(); len(got) == 0 {
		t.Error("render failed")
	}
}

func TestCalendarNewTaskIsPrefilledWithTheDay(t *testing.T) {
	a, _ := formApp(t)
	press(a, "4", "l", "l", "n")
	if a.mode != mForm {
		t.Fatal("n on the calendar opens the form")
	}
	want := a.calSel.Format("2006-01-02") + " 09:00"
	if a.fs.f.Vals["when"] != "once" || a.fs.f.Vals["once_at"] != want {
		t.Errorf("when=%q once_at=%q, want %q", a.fs.f.Vals["when"], a.fs.f.Vals["once_at"], want)
	}
}

func TestTypingInFormDoesNotTriggerKeys(t *testing.T) {
	a, _ := formApp(t)
	press(a, "n", "q", "?", "j", "n", "3")
	if a.quit || a.overlay != oNone || a.tab != 0 || a.mode != mForm {
		t.Fatalf("letters must go into the field: quit=%v overlay=%v tab=%d", a.quit, a.overlay, a.tab)
	}
	if got := a.fs.f.Vals["title"]; got != "q?jn3" {
		t.Errorf("title = %q", got)
	}
}

func TestToolsFieldTicksWithSpace(t *testing.T) {
	a, _ := formApp(t)
	press(a, "n")
	if _, ok := a.fs.field("tools"); ok {
		t.Fatal("Default permission must not show the allowed tools")
	}
	a.fs.f.Set("permission", "acceptEdits")
	goTo(t, a, "tools")
	press(a, "right", "right", "right", " ") // Read, Grep, Glob are ticked; move to Edit and tick it
	if got := a.fs.f.Vals["tools"]; got != "Read,Grep,Glob,Edit" {
		t.Fatalf("tools = %q", got)
	}
	press(a, "x") // x also toggles: untick it again
	if got := a.fs.f.Vals["tools"]; got != "Read,Grep,Glob" {
		t.Errorf("tools = %q", got)
	}
}

// Choosing a template asks before it replaces a prompt you wrote; No keeps the text and the old choice.
func TestTemplateAsksBeforeReplacing(t *testing.T) {
	a, _ := formApp(t)
	os.MkdirAll(config.TemplatesDir(), 0o755)
	os.WriteFile(filepath.Join(config.TemplatesDir(), "brief.md"), []byte("Make a brief"), 0o644)
	press(a, "n")
	goTo(t, a, "template")
	press(a, "right") // the prompt is empty: the template loads at once
	if a.overlay != oNone || a.fs.f.Vals["prompt"] != "Make a brief" {
		t.Fatalf("an empty prompt takes the template: overlay=%v prompt=%q", a.overlay, a.fs.f.Vals["prompt"])
	}
	press(a, "left") // still the template's own text: Blank empties it
	if a.overlay != oNone || a.fs.f.Vals["prompt"] != "" {
		t.Fatalf("Blank must empty an unchanged template prompt: %q", a.fs.f.Vals["prompt"])
	}
	a.fs.f.Vals["prompt"] = "my own words"
	press(a, "right")
	if a.overlay != oConfirm || a.yes {
		t.Fatal("replacing your text must ask, with No as the default")
	}
	press(a, "n")
	if a.fs.f.Vals["prompt"] != "my own words" || a.fs.f.Vals["template"] != "" {
		t.Fatalf("No keeps the text and the old choice: %q %q", a.fs.f.Vals["prompt"], a.fs.f.Vals["template"])
	}
	press(a, "right", "y")
	if a.fs.f.Vals["prompt"] != "Make a brief" || a.fs.area.Value() != "Make a brief" {
		t.Fatalf("yes replaces the prompt: %q", a.fs.f.Vals["prompt"])
	}
}

// Moving the cursor never moves the rows: the help of the field you are on has its own panel.
func TestFormRowsStayWhileCursorMoves(t *testing.T) {
	a, _ := formApp(t)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "n")
	row := func(label string) int {
		for i, l := range strings.Split(ansi.Strip(a.render()), "\n") {
			if strings.Contains(l, label) {
				return i
			}
		}
		return -1
	}
	want := row("Save only")
	for _, id := range []string{"title", "prompt", "project", "effort", "when"} {
		goTo(t, a, id)
		if got := row("Save only"); got != want {
			t.Errorf("on %s the When row moved from line %d to %d", id, want, got)
		}
	}
	if screen := ansi.Strip(a.render()); !strings.Contains(screen, "Help · When") {
		t.Errorf("the help panel must name the field you are on:\n%s", screen)
	}
}
