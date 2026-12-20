// The Goals tab makes a goal from its form, shows what the goal folder says, and pauses the sessions.
package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/report"
	"orch/internal/runner"
	"orch/internal/task"
)

func goalApp(t *testing.T) (*App, task.Store) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	store := task.Store{Dir: t.TempDir()}
	a := NewLive(Live{R: runner.Runner{Store: store, Cfg: config.Config{Models: []string{"sonnet"}}}})
	a.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return a, store
}

func typeText(a *App, s string) {
	for _, r := range s {
		press(a, string(r))
	}
}

// runAction runs the background part of an a.act command: the last command of a batch.
func runAction(t *testing.T, a *App, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[len(batch)-1]()
	}
	if m, ok := msg.(actionMsg); ok && m.err != nil {
		t.Fatalf("action failed: %v", m.err)
	}
}

func TestGoalFormMakesGoal(t *testing.T) {
	a, store := goalApp(t)
	dir, pdf := filepath.Join(t.TempDir(), "book"), filepath.Join(t.TempDir(), "b.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644)
	press(a, "5", "n")
	if a.mode != mProject || a.pe.g == nil || a.pe.cur != "title" {
		t.Fatalf("the goal form did not open: mode=%v", a.mode)
	}
	press(a, "tab", "tab")
	typeText(a, pdf)
	for a.pe.cur != "plan" {
		press(a, "tab")
	}
	press(a, "right") // No: do not start the plan session, so no claude is needed here
	for a.pe.cur != idSave {
		press(a, "tab")
	}
	press(a, "enter")
	if a.pe == nil || !strings.Contains(a.pe.err, "title") || a.pe.cur != "title" {
		t.Fatalf("an empty title must stop the save on the title field: %+v", a.pe)
	}
	typeText(a, "Clean Code")
	press(a, "tab")
	typeText(a, dir)
	for a.pe.cur != idSave {
		press(a, "tab")
	}
	cmd := a.projectEditKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.mode != mMain || a.tab != tabGoals {
		t.Fatalf("save must close the form on the Goals tab: mode=%v tab=%d", a.mode, a.tab)
	}
	runAction(t, a, cmd)
	tasks, _, _ := store.List()
	if len(tasks) != 2 || tasks[0].Kind != "goal" || tasks[0].Title != "Clean Code" || tasks[0].Schedule != "0 8 * * *" {
		t.Fatalf("saved %+v", tasks)
	}
	if p := tasks[1]; p.Kind != "plan" || p.Goal != tasks[0].ID || p.Title != "Plan · Clean Code" || p.Schedule != "" {
		t.Fatalf("the plan task: %+v", p)
	}
	a.Update(a.load()())
	if screen := ansi.Strip(a.render()); !strings.Contains(screen, "T2 makes it with you") {
		t.Errorf("the goal must point to its plan task:\n%s", screen)
	}
	if w := a.goalWork(a.goalRows()[0]); a.src[w].ID != tasks[1].ID {
		t.Errorf("while the plan is open, keys act on the plan task, got %s", a.src[w].ID)
	}
	press(a, "n") // a second goal on the same folder is refused
	a.pe.input("title").set("Again")
	a.pe.g.Set("title", "Again")
	a.pe.input("dir").set(dir)
	a.pe.g.Set("dir", dir)
	a.pe.cur = idSave
	if a.projectEditKey(tea.KeyPressMsg{Code: tea.KeyEnter}); a.pe == nil || !strings.Contains(a.pe.err, "already uses this folder") {
		t.Fatalf("a second goal on one folder must be refused, pe=%+v", a.pe)
	}
	press(a, "esc", "esc")
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [ ] 01 Intro · pages 1-20\n"), 0o644) // you approved the plan
	a.Update(a.load()())
	if p, _ := store.Get(tasks[1].ID); p.Status != "done" {
		t.Errorf("a plan task is done once PLAN.md exists, status %q", p.Status)
	}
	for _, f := range []string{"book.pdf", "GOAL.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestGoalsTabShowsAndPauses(t *testing.T) {
	a, store := goalApp(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [x] 01 Intro · pages 1-20\n- [ ] 02 Names · pages 21-40\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "progress.md"), []byte("---\npart: 02 Names\nstatus: failed\nlast_score: 65\n---\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "LOG.md"), []byte("2026-12-19 · 02 · attempt 1 · 65% · FAIL\n"), 0o644)
	tk := task.Task{Title: "Clean Code", Kind: "goal", Dir: dir, Prompt: "p", Schedule: "0 8 * * *", Enabled: true}
	store.Save(&tk)
	a.Update(a.load()()) // no claude here: the error only hides sessions
	press(a, "5")
	screen := ansi.Strip(a.render())
	for _, want := range []string{"1/2", "failed", "65%", "Plan · 1 of 2 passed", "▸ 02 Names", "every day at 08:00", "FAIL"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the Goals tab has no %q:\n%s", want, screen)
		}
	}
	runAction(t, a, a.goalKey(keyOf("p")))
	if got, _ := store.Get(tk.ID); got.Enabled {
		t.Fatal("p must pause the goal")
	}
	a.Update(a.load()())
	if screen := ansi.Strip(a.render()); !strings.Contains(screen, "paused") {
		t.Errorf("a paused goal must say so:\n%s", screen)
	}
	press(a, "enter", "esc")
	if a.tab != tabGoals {
		t.Errorf("esc on the task page must go back to Goals, tab=%d", a.tab)
	}
}

// o opens the goal's files; a quiz shows its date and result, and enter shows the file text.
func TestGoalNotesReader(t *testing.T) {
	a, store := goalApp(t)
	dir := t.TempDir()
	part := filepath.Join(dir, "parts", "03-functions")
	os.MkdirAll(part, 0o755)
	os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte("- [ ] 03 Functions\n"), 0o644)
	os.WriteFile(filepath.Join(part, "lesson.md"), []byte("# Functions\nSmall functions do one thing.\n"), 0o644)
	os.WriteFile(filepath.Join(part, "quiz-2026-12-19-1.md"), []byte("# Quiz\nScore: 65% · FAIL\n## Q1\nWhat is a side effect?\nYour answer: b · wrong\n"), 0o644)
	tk := task.Task{Title: "Clean Code", Kind: "goal", Dir: dir, Prompt: "p", Schedule: "0 8 * * *", Enabled: true}
	store.Save(&tk)
	a.Update(a.load()())
	press(a, "5", "o")
	if a.mode != mNotes {
		t.Fatalf("o must open the notes, mode=%v toast=%q", a.mode, a.toast)
	}
	screen := ansi.Strip(a.render())
	for _, want := range []string{"03-functions", "Lesson", "Quiz 2026-12-19 · try 1", "65% FAIL"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the notes list has no %q:\n%s", want, screen)
		}
	}
	press(a, "down", "down", "enter")
	if screen := ansi.Strip(a.render()); !strings.Contains(screen, "What is a side effect?") {
		t.Errorf("enter must show the quiz text:\n%s", screen)
	}
	press(a, "esc", "esc")
	if a.mode != mMain || a.tab != tabGoals {
		t.Errorf("esc twice must go back to Goals: mode=%v", a.mode)
	}
}

// When Claude does not trust the goal folder, r asks to open claude there instead of only showing the error.
func TestGoalRunAsksForTrust(t *testing.T) {
	a, store := goalApp(t)
	fake := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'Workspace not trusted. Run claude once.' >&2\nexit 1\n"), 0o755)
	a.live.R.Claude = claudecli.Client{Path: fake}
	tk := task.Task{Title: "Book", Kind: "goal", Dir: t.TempDir(), Prompt: "p", Schedule: "0 8 * * *", Enabled: true}
	store.Save(&tk)
	a.Update(a.load()())
	press(a, "5")
	cmd := a.goalKey(keyOf("r"))
	msg := cmd().(tea.BatchMsg)
	a.Update(msg[len(msg)-1]())
	if a.overlay != oConfirm || a.ask == nil || a.ask.title != "Trust this folder" {
		t.Fatalf("want the trust question, overlay=%v fail=%q", a.overlay, a.fail)
	}
}

// o on a task opens its reports and heads-up, rendered as Markdown.
func TestTaskReports(t *testing.T) {
	a, store := goalApp(t)
	a.live.R.Cfg.TasksDir = store.Dir
	tk := task.Task{Title: "Fix flaky", Dir: t.TempDir(), Prompt: "p", Enabled: true}
	store.Save(&tk)
	reply := "Done.\n\n## Summary\nBefore: **failed** 1 in 5. Now: passes.\n\n## Heads up\n- Adds 2 s to the suite.\n"
	if err := report.Record(store.Dir, tk, task.Run{Run: 1, SessionID: "s1"}, func(string) string { return reply }); err != nil {
		t.Fatal(err)
	}
	a.Update(a.load()())
	press(a, "3", "enter", "o")
	if a.mode != mNotes {
		t.Fatalf("o must open the reports, toast=%q", a.toast)
	}
	press(a, "down", "enter")
	screen := ansi.Strip(a.render())
	for _, want := range []string{"Heads up", "Reports", "Before: failed 1 in 5", "Adds 2 s to the suite"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "**failed**") {
		t.Error("Markdown must be rendered, not shown raw")
	}
}

// The Instructions box takes many lines, and they land in GOAL.md for the tutor.
func TestGoalFormInstructions(t *testing.T) {
	a, _ := goalApp(t)
	dir, pdf := filepath.Join(t.TempDir(), "book"), filepath.Join(t.TempDir(), "b.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644)
	press(a, "5", "n")
	typeText(a, "DDIA")
	press(a, "tab")
	typeText(a, dir)
	press(a, "tab")
	typeText(a, pdf)
	press(a, "tab")
	if a.pe.cur != "notes" {
		t.Fatalf("after the PDF comes Instructions, got %s", a.pe.cur)
	}
	typeText(a, "Skip part one.")
	press(a, "enter")
	typeText(a, "Teach leader election.")
	if screen := ansi.Strip(a.render()); !strings.Contains(screen, "Instructions") || !strings.Contains(screen, "Teach leader election.") {
		t.Fatalf("the box must show the text:\n%s", screen)
	}
	for a.pe.cur != "plan" {
		press(a, "tab")
	}
	press(a, "right")
	for a.pe.cur != idSave {
		press(a, "tab")
	}
	runAction(t, a, a.projectEditKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	data, _ := os.ReadFile(filepath.Join(dir, "GOAL.md"))
	if !strings.Contains(string(data), "Skip part one.\nTeach leader election.") {
		t.Fatalf("GOAL.md:\n%s", data)
	}
}

// The Goals tab acts on the newest session: Build lists sessions newest first.
func TestGoalNowIsNewest(t *testing.T) {
	a := &App{tasks: []Task{{Sessions: []Sess{{Run: 2}, {Run: 1}}}, {}}}
	if a.goalNow(0) != 0 || a.goalNow(1) != -1 {
		t.Errorf("goalNow = %d, %d; want 0 (run 2) and -1", a.goalNow(0), a.goalNow(1))
	}
}

// D on a goal asks first, and says the plan task goes too and the folder stays.
func TestGoalDeleteSaysWhatGoes(t *testing.T) {
	a, store := goalApp(t)
	dir := t.TempDir()
	g := task.Task{Title: "Book", Kind: "goal", Dir: dir, Prompt: "p", Enabled: true}
	store.Save(&g)
	p := task.Task{Title: "Plan · Book", Kind: "plan", Goal: g.ID, Dir: dir, Prompt: "p", Enabled: true}
	store.Save(&p)
	a.Update(a.load()())
	press(a, "5", "D")
	screen := ansi.Strip(a.render())
	for _, want := range []string{"for good", "plan task " + p.ID + " is deleted too", "your notes stay"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the popup has no %q:\n%s", want, screen)
		}
	}
	if a.yes {
		t.Error("the default answer must be No")
	}
}

// When the goal cannot be made, the form opens again with what you typed and the error.
func TestGoalFormComesBackOnFailure(t *testing.T) {
	a, _ := goalApp(t)
	file := filepath.Join(t.TempDir(), "afile")
	os.WriteFile(file, []byte("x"), 0o644)
	press(a, "5", "n")
	for id, v := range map[string]string{"title": "Book", "dir": filepath.Join(file, "sub"), "pdf": file, "plan": "no"} {
		a.pe.g.Set(id, v)
		if in := a.pe.input(id); in != nil {
			in.set(v)
		}
	}
	a.pe.cur = idSave
	cmd := a.projectEditKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.mode != mMain || cmd == nil {
		t.Fatalf("save closes the form and works in the background: mode=%v", a.mode)
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[len(batch)-1]()
	}
	a.Update(msg)
	if a.mode != mProject || a.pe == nil || a.pe.err == "" || a.pe.g.Val("title") != "Book" {
		t.Fatalf("the form must come back with the text and the error: mode=%v pe=%+v", a.mode, a.pe)
	}
}
