package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/runner"
	"orch/internal/task"
)

// typeInto types text into the focused text field of the project form.
func typeInto(a *App, text string) {
	for _, r := range text {
		a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// Add (local folder), fail validation, edit (rename), and delete a project from the Projects tab, against a temp config.yaml.
func TestProjectsTabAddEditDelete(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	folder := t.TempDir()
	a := NewLive(Live{})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	press(a, "2", "n")
	if a.mode != mProject || a.pe.cur != "name" {
		t.Fatal("n opens the form on the name")
	}
	typeInto(a, "abc")
	a.pe.cur = form.RepoID(0, "path")
	typeInto(a, "/nope/not/here")
	a.pe.cur = idSave
	press(a, "enter")
	if a.mode != mProject || !strings.Contains(a.pe.err, "does not exist") || a.pe.cur != form.RepoID(0, "path") {
		t.Fatalf("a bad folder must stay in the form on the folder row, got mode=%v cur=%q err=%q", a.mode, a.pe.cur, a.pe.err)
	}
	a.pe.input(a.pe.cur).set(folder)
	a.pe.f.Set(a.pe.cur, folder)
	a.pe.cur = idSave
	press(a, "enter")
	if a.mode != mMain || len(a.projectNames()) != 1 || a.projectNames()[0] != "abc" {
		t.Fatalf("save: mode=%v projects=%v", a.mode, a.projectNames())
	}
	if _, err := os.Stat(config.Path()); err != nil {
		t.Fatal("config.yaml was not written")
	}

	press(a, "e")
	if a.pe.f.Vals["name"] != "abc" || a.pe.f.Vals[form.RepoID(0, "path")] != folder {
		t.Fatalf("the form must show the saved project, got %v", a.pe.f.Vals)
	}
	a.pe.cur = "name"
	typeInto(a, "z")
	a.pe.cur = idSave
	press(a, "enter")
	if got := a.projectNames(); len(got) != 1 || got[0] != "abcz" {
		t.Fatalf("rename: projects=%v", got)
	}
	if !strings.Contains(a.render(), "abcz") {
		t.Error("the list should show the project")
	}

	press(a, "x")
	if a.overlay != oDeleteProject {
		t.Fatal("x asks before it deletes")
	}
	press(a, "n")
	if len(a.projectNames()) != 1 {
		t.Fatal("No keeps the project")
	}
	press(a, "x", "y")
	if len(a.projectNames()) != 0 {
		t.Errorf("delete: projects=%v", a.projectNames())
	}
}

// A repo can be added and removed with the buttons, a remote repo shows a URL row, and every repo asks about worktrunk.
func TestProjectFormReposAndRemote(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "2", "n")
	a.pe.cur = "repo.add"
	press(a, "enter")
	if a.pe.f.Repos != 2 || a.pe.cur != form.RepoID(1, "name") {
		t.Fatalf("repos=%d cur=%q: + Add repo must add one and move to it", a.pe.f.Repos, a.pe.cur)
	}
	a.pe.cur = form.RepoID(1, "source")
	press(a, "right")
	out := ansi.Strip(a.render())
	for _, want := range []string{"Repo 1", "Repo 2", "Git URL", "Clone into", "Worktrunk", "Remove this repo", "+ Add repo", "Summary"} {
		if !strings.Contains(out, want) {
			t.Errorf("the form misses %q:\n%s", want, out)
		}
	}
	a.pe.cur = form.RepoID(1, "remove")
	press(a, "enter")
	if a.pe.f.Repos != 1 {
		t.Errorf("Remove this repo: repos=%d", a.pe.f.Repos)
	}
}

func TestProjectFormAsksBeforeDiscarding(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	press(a, "2", "e", "esc")
	if a.mode != mMain {
		t.Fatal("esc with no changes closes at once")
	}
	press(a, "e")
	typeInto(a, "x")
	press(a, "esc")
	if a.mode != mProject || !a.pe.armed {
		t.Fatal("esc with changes asks")
	}
	press(a, "down")
	if a.mode != mProject || a.pe.armed {
		t.Fatal("another key keeps editing")
	}
	press(a, "esc", "esc")
	if a.mode != mMain {
		t.Error("esc twice discards")
	}
}

// A remote repo is cloned by git before the project is saved; a failed clone keeps the form open.
func TestProjectSaveClonesRemote(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	src := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.email=a@b.c", "-c", "user.name=t", "commit", "--allow-empty", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", src}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	dest := filepath.Join(t.TempDir(), "app")
	a := NewLive(Live{})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	press(a, "2", "n")
	f := a.pe.f
	f.Set("name", "app")
	f.Set(form.RepoID(0, "source"), "remote")
	f.Set(form.RepoID(0, "remote"), src)
	f.Set(form.RepoID(0, "path"), dest)
	cmd := a.projectSave()
	if cmd == nil || a.mode != mProject {
		t.Fatalf("a missing folder with a remote must start a clone, cmd=%v mode=%v", cmd, a.mode)
	}
	// The terminal run itself is tested in runner. Here: a failed clone stays in the form, a good one saves.
	a.projectCloned(cloneDoneMsg{"main", errors.New("exit status 1")})
	if a.mode != mProject || !strings.Contains(a.pe.err, "setting up main failed") || a.pe.cur != form.RepoID(0, "remote") {
		t.Fatalf("failed clone: mode=%v cur=%q err=%q", a.mode, a.pe.cur, a.pe.err)
	}
	if out, err := runner.SetupCommand(src, dest, runner.LayoutClone, "", true).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	a.projectCloned(cloneDoneMsg{"main", nil}) // no repo is left to clone
	if a.mode != mMain || len(a.projectNames()) != 1 {
		t.Fatalf("after the clone the project is saved: mode=%v projects=%v err=%q", a.mode, a.projectNames(), a.pe.err)
	}
	cfg, _ := config.Load()
	if r := cfg.Projects["app"].Repos["main"]; r.Remote != src || r.Path != dest {
		t.Errorf("saved repo = %+v", r)
	}
}

// Enter opens a project: only its tasks show, n starts a task for it, esc goes back, a tab key leaves it.
func TestProjectPage(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	all := len(a.visibleTasks())
	press(a, "2")
	if a.projOpen != "" || strings.Contains(ansi.Strip(a.render()), "Tasks ·") {
		t.Fatal("the list must not show tasks or details")
	}
	press(a, "j", "enter") // infra: T09 and T22
	if a.projOpen != "infra" || len(a.visibleTasks()) != 2 {
		t.Fatalf("open=%q tasks=%d, want infra with 2 tasks of %d", a.projOpen, len(a.visibleTasks()), all)
	}
	out := ansi.Strip(a.render())
	for _, want := range []string{"Projects › infra", "Repos", "T09", "T22"} {
		if !strings.Contains(out, want) {
			t.Errorf("project page misses %q", want)
		}
	}
	press(a, "n")
	if a.mode != mForm || a.fs.f.Vals["project"] != "infra" {
		t.Fatalf("n must start a task of the project, got mode=%v project=%q", a.mode, a.fs.f.Vals["project"])
	}
	press(a, "esc")
	press(a, "esc")
	if a.projOpen != "" || a.tab != tabProjects {
		t.Fatal("esc leaves the project")
	}
	press(a, "enter", "3")
	if a.tab != tabTasks || a.projOpen != "" || len(a.visibleTasks()) != all {
		t.Errorf("the Tasks tab shows every task again: tab=%d tasks=%d", a.tab, len(a.visibleTasks()))
	}
}

// Renaming a repo in the project form renames it in the tasks that use it, the lead too.
func TestRepoRenameFollowsTasks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	be, fe := t.TempDir(), t.TempDir()
	if _, err := config.SaveProject("", "shop", config.Project{Repos: map[string]config.Repo{"be": {Path: be}, "fe": {Path: fe}}}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	store := task.Store{Dir: cfg.TasksDir}
	tk := task.Task{Title: "Field", Project: "shop", Repos: []string{"fe", "be"}, Lead: "be", Prompt: "p"}
	other := task.Task{Title: "Front", Project: "shop", Repos: []string{"fe"}, Prompt: "p"}
	store.Save(&tk)
	store.Save(&other)
	a := NewLive(Live{R: runner.New(cfg)})
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	a.Update(a.load()())
	press(a, "2", "e")
	id := form.RepoID(0, "name") // repos are listed by name: be first
	a.pe.cur = id
	a.pe.f.Set(id, "backend")
	a.pe.input(id).set("backend")
	a.pe.cur = idSave
	press(a, "enter")
	if a.mode != mMain {
		t.Fatalf("save failed: %q", a.pe.err)
	}
	got, _ := store.Get(tk.ID)
	if strings.Join(got.Repos, ",") != "fe,backend" || got.Lead != "backend" {
		t.Errorf("task repos %v lead %q, want fe,backend and backend", got.Repos, got.Lead)
	}
	if o, _ := store.Get(other.ID); strings.Join(o.Repos, ",") != "fe" {
		t.Errorf("a task without the repo must stay: %v", o.Repos)
	}
}
