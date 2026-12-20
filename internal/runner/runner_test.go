package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/task"
)

// fake claude: `agents` prints a list that includes the session once `--bg` was seen.
const fakeClaude = `#!/bin/sh
state="$FAKE_DIR/started"
case "$1" in
  agents)
    if [ -f "$state" ]; then
      echo '[{"id":"abc12345","cwd":"'"$FAKE_CWD"'","kind":"background","startedAt":9999999999999,"sessionId":"abc12345-full","name":"T1-hello-r1","state":"working"}]'
    else echo '[]'; fi ;;
  --bg) touch "$state"; echo "$*" >> "$FAKE_DIR/args"; echo started ;;
  --resume) echo "$*" >> "$FAKE_DIR/args"; echo started ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
`

func TestRun(t *testing.T) {
	dir := t.TempDir()
	proj := t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(fakeClaude), 0o755)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_CWD", proj)

	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 3,
		Projects: map[string]config.Project{"p": {Path: proj}}}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Hello", Project: "p", Prompt: "hi", Isolate: true, Enabled: true}
	if err := r.Store.Save(&tk); err != nil {
		t.Fatal(err)
	}
	run, err := r.Run(tk, "manual")
	if err != nil || run.Run != 1 || run.SessionID != "abc12345-full" {
		t.Fatalf("run = %+v, err = %v", run, err)
	}
	rows, err := r.Sessions(tk)
	if err != nil || len(rows) != 1 || rows[0].State != "working" {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
	if _, err := r.Pick(tk, 1); err != nil {
		t.Error(err)
	}
}

// Tweak checks: a busy session cannot continue, fork is not a way, and an empty prompt or a strange session fails.
func TestTweakRefuses(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(fakeClaude), 0o755)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_CWD", folder)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 3}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Hello", Dir: folder, Prompt: "hi", Enabled: true}
	r.Store.Save(&tk)
	first, err := r.Run(tk, "manual")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		picks  []Pick
		prompt string
		want   string
	}{
		{[]Pick{{first.SessionID, "continue"}}, "more", "still working"},
		{[]Pick{{first.SessionID, "fork"}}, "more", "unknown way"},
		{[]Pick{{"nope", "new"}}, "more", "not a session of T1"},
		{[]Pick{{first.SessionID, "new"}}, "  ", "prompt is empty"},
		{nil, "more", "no session picked"},
	} {
		if _, err := r.Tweak(tk, c.picks, c.prompt); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err = %v, want %q", c.picks, err, c.want)
		}
	}
}

// fake claude for two repos: every --bg session is kept in a file with its name and folder, and agents lists them as done.
const fakeRepos = `#!/bin/sh
log="$FAKE_DIR/sessions"
case "$1" in
  agents)
    printf '['; sep=''
    if [ -f "$log" ]; then
      while IFS='|' read -r id name cwd; do
        printf '%s{"id":"%s","cwd":"%s","kind":"background","startedAt":9999999999999,"sessionId":"%s-full","name":"%s","state":"done"}' "$sep" "$id" "$cwd" "$id" "$name"
        sep=','
      done < "$log"
    fi
    echo ']' ;;
  --bg) n=0; [ -f "$log" ] && n=$(($(wc -l < "$log"))); echo "s$n|$3|$(pwd)" >> "$log"; printf '%s\n' "$*" > "$FAKE_DIR/args-$3"; echo started ;;
  --resume) printf '%s\n' "$*" > "$FAKE_DIR/args-resume-$2"; echo started ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
`

// The whole flow of a task with two repos, see docs/07-user-manual.md, "Review, then done":
// the first run sends the prompt to the lead repo and tells the other to wait; a tweak picks a way per session,
// sends the prompt to the first pick, and tells the other picked session to wait for it; a skipped session gets nothing.
func TestTwoRepoRunAndTweak(t *testing.T) {
	dir, be, fe := t.TempDir(), t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(fakeRepos), 0o755)
	t.Setenv("FAKE_DIR", dir)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 6,
		Projects: map[string]config.Project{"p": {Repos: map[string]config.Repo{"be": {Path: be}, "fe": {Path: fe}}}}}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Login", Project: "p", Repos: []string{"be", "fe"}, Lead: "fe", Prompt: "build the login page", Enabled: true}
	r.Store.Save(&tk)
	args := func(name string) string { b, _ := os.ReadFile(filepath.Join(dir, "args-"+name)); return string(b) }

	lead, err := r.Run(tk, "manual")
	if err != nil {
		t.Fatal(err)
	}
	runs, _ := r.Store.ReadRuns("T1")
	if len(runs) != 2 || lead.Repo != "fe" || runs[0].Repo != "be" || runs[0].SessionID == lead.SessionID {
		t.Fatalf("first run: lead %+v, runs %+v", lead, runs)
	}
	beRun, feRun := runs[0], runs[1]
	if beRun.Name != "be-"+feRun.Name {
		t.Errorf("names must differ: be %q, fe %q", beRun.Name, feRun.Name)
	}
	if a := args(feRun.Name); !strings.Contains(a, "build the login page") || !strings.Contains(a, beRun.Name) {
		t.Errorf("the lead (fe) gets the prompt and the be session's name:\n%s", a)
	}
	if a := args(beRun.Name); strings.Contains(a, "build the login page") || !strings.Contains(a, "The lead session is "+feRun.Name+". Do nothing until it sends you a message") {
		t.Errorf("be must wait for fe:\n%s", a)
	}

	// Tweak: be continues and gets the prompt; fe starts again as a new session that waits for be.
	line, err := r.Tweak(tk, []Pick{{beRun.SessionID, "continue"}, {feRun.SessionID, "new"}}, "show errors under the field")
	if err != nil {
		t.Fatal(err)
	}
	feNew := feRun.Name + "-r2"
	if line.Run != 2 || line.Repo != "be" || line.SessionID != beRun.SessionID || line.Trigger != "continue" || line.Prompt != "show errors under the field" {
		t.Errorf("the lead line: %+v", line)
	}
	if a := args("resume-" + beRun.SessionID); !strings.Contains(a, "--resume "+beRun.SessionID+" --bg") || !strings.Contains(a, "show errors under the field") || !strings.Contains(a, feNew) {
		t.Errorf("be continues with the prompt and fe's new name:\n%s", a)
	}
	if a := args(feNew); !strings.Contains(a, "You take over task T1 (Login)") || !strings.Contains(a, "The lead session is "+beRun.Name) || strings.Contains(a, "show errors") {
		t.Errorf("the new fe session knows the task and waits for be:\n%s", a)
	}
	if runs, _ = r.Store.ReadRuns("T1"); len(runs) != 4 || runs[2].Repo != "fe" || runs[2].Trigger != "new" || runs[2].Dir != fe || runs[2].Prompt == "" {
		t.Errorf("run 2 has a line per session, each in its own folder, with the prompt: %+v", runs[2:])
	}

	// Tweak with be skipped: only fe runs, it gets the prompt, and it is not told to wait for anyone.
	if _, err := r.Tweak(tk, []Pick{{runs[2].SessionID, "continue"}}, "smaller font"); err != nil {
		t.Fatal(err)
	}
	if a := args("resume-" + runs[2].SessionID); !strings.Contains(a, "smaller font") || strings.Contains(a, "more sessions") {
		t.Errorf("a single pick gets only the prompt:\n%s", a)
	}
	if runs, _ = r.Store.ReadRuns("T1"); len(runs) != 5 || runs[4].Run != 3 || runs[4].Repo != "fe" {
		t.Errorf("run 3 has one line, for fe: %+v", runs[4:])
	}
	if got, _ := r.Store.Get("T1"); got.Status != "review" {
		t.Errorf("status = %q, want review", got.Status)
	}
}

func TestRunRefusesUnknownProject(t *testing.T) {
	r := Runner{Cfg: config.Config{}}
	if _, err := r.Run(task.Task{ID: "T1", Project: "nope"}, "manual"); err == nil {
		t.Fatal("expected error")
	}
}

func TestRunWithoutProjectUsesTaskDir(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(fakeClaude), 0o755)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_CWD", folder)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 3}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Hello", Dir: folder, Prompt: "hi", Enabled: true}
	r.Store.Save(&tk)
	run, err := r.Run(tk, "manual")
	if err != nil || run.Dir != folder || run.Repo != "" || run.Name != "T1-hello-r1" {
		t.Fatalf("run = %+v, err = %v", run, err)
	}
	if _, err := r.Run(task.Task{ID: "T2", Prompt: "x"}, "manual"); err == nil {
		t.Error("a task with no project and no dir must fail")
	}
}

// Layout clone on a folder that is not a git repo runs in place: no worktree, no error.
func TestRunCloneLayoutOnPlainFolder(t *testing.T) {
	dir, proj := t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(fakeClaude), 0o755)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_CWD", proj)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 3,
		Projects: map[string]config.Project{"p": {Repos: map[string]config.Repo{"notes": {Path: proj, Layout: LayoutClone}}}}}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Hello", Project: "p", Prompt: "hi", Isolate: true, Enabled: true}
	if err := r.Store.Save(&tk); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(tk, "manual"); err != nil {
		t.Fatalf("a plain folder with layout clone must run in place: %v", err)
	}
}

// Answering a session that waits for you stops it, then resumes the same chat with the answer.
func TestTweakAnswersWaitingSession(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(`#!/bin/sh
case "$1" in
  agents) echo '[{"id":"w1","sessionId":"sid-1","state":"blocked"}]' ;;
  stop) echo "stop $2" >> "$FAKE_DIR/args" ;;
  --resume) echo "resume $2" >> "$FAKE_DIR/args" ;;
  *) exit 1 ;;
esac
`), 0o755)
	t.Setenv("FAKE_DIR", dir)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: 1}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Quiz", Dir: folder, Prompt: "p", Isolate: false}
	r.Store.Save(&tk)
	r.Store.AppendRun(tk.ID, task.Run{Run: 1, SessionID: "sid-1", ShortID: "w1", Name: "T1-quiz-r1", Dir: folder})
	if _, err := r.Tweak(tk, []Pick{{Session: "sid-1", How: "continue"}}, "Q1: b"); err != nil {
		t.Fatal(err)
	}
	if args, _ := os.ReadFile(filepath.Join(dir, "args")); string(args) != "stop w1\nresume sid-1\n" {
		t.Fatalf("calls:\n%s", args)
	}
}

// Delete stops and removes the sessions of a goal and of its plan task, then both files. The goal folder stays.
func TestDeleteGoalTakesPlan(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(`#!/bin/sh
case "$1" in
  agents) echo '[{"id":"g","sessionId":"sid-g","state":"working"},{"id":"p","sessionId":"sid-p","state":"done"},{"id":"o","sessionId":"sid-o","state":"working"}]' ;;
  stop|rm) echo "$1 $2" >> "$FAKE_DIR/calls" ;;
  *) exit 1 ;;
esac
`), 0o755)
	t.Setenv("FAKE_DIR", dir)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks")}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	g := task.Task{Title: "Book", Kind: "goal", Dir: folder, Prompt: "p"}
	r.Store.Save(&g)
	p := task.Task{Title: "Plan · Book", Kind: "plan", Goal: g.ID, Dir: folder, Prompt: "p"}
	r.Store.Save(&p)
	other := task.Task{Title: "Other", Dir: folder, Prompt: "p"}
	r.Store.Save(&other)
	r.Store.AppendRun(g.ID, task.Run{Run: 1, SessionID: "sid-g"})
	r.Store.AppendRun(p.ID, task.Run{Run: 1, SessionID: "sid-p"})
	r.Store.AppendRun(other.ID, task.Run{Run: 1, SessionID: "sid-o"})

	if why := r.Blocked(p, []claudecli.Session{{SessionID: "sid-p", State: "done"}}); !strings.Contains(why, "still open") {
		t.Errorf("a plan waiting for approve must block a second plan session, got %q", why)
	}
	if kept, err := r.Delete(g); err != nil || kept != 0 {
		t.Fatalf("Delete: kept=%d err=%v", kept, err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if got := string(calls); got != "stop g\nrm g\nrm p\n" {
		t.Errorf("claude calls = %q: stop the live goal session, rm both, never touch other tasks", got)
	}
	if tasks, _, _ := r.Store.List(); len(tasks) != 1 || tasks[0].ID != other.ID {
		t.Errorf("left %+v, want only %s", tasks, other.ID)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Error("the goal folder must stay")
	}
}

// When the lead session of a 2-repo run fails to start, the run is undone: the peer session is stopped and
// removed, no run line stays, and the worktrees and branches made for the run are gone.
func TestFailedMultiRepoStartIsUndone(t *testing.T) {
	dir := t.TempDir()
	repo := func(name string) string {
		p := filepath.Join(t.TempDir(), name)
		for _, args := range [][]string{{"init", "-q", p}, {"-C", p, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		return p
	}
	be, fe := repo("be"), repo("fe")
	fake := filepath.Join(dir, "claude")
	os.WriteFile(fake, []byte(`#!/bin/sh
f="$FAKE_DIR/agents.json"
case "$1" in
  agents) cat "$f" 2>/dev/null || echo '[]' ;;
  --bg) case "$3" in be-*) echo "lead broke" >&2; exit 1 ;; esac
    echo '[{"id":"peer","cwd":"'"$PWD"'","kind":"background","startedAt":9999999999999,"sessionId":"sid-peer","name":"'"$3"'","state":"working"}]' > "$f" ;;
  stop|rm) echo "$1 $2" >> "$FAKE_DIR/calls" ;;
  *) exit 1 ;;
esac
`), 0o755)
	t.Setenv("FAKE_DIR", dir)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), Projects: map[string]config.Project{"shop": {Repos: map[string]config.Repo{
		"be": {Path: be, Prefix: "be", Layout: LayoutClone}, "fe": {Path: fe, Prefix: "fe", Layout: LayoutClone}}}}}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: fake}}
	tk := task.Task{Title: "Field", Project: "shop", Repos: []string{"be", "fe"}, Prompt: "p", Isolate: true}
	r.Store.Save(&tk)

	_, err := r.Run(tk, "manual")
	if err == nil || !strings.Contains(err.Error(), "lead broke") || !strings.Contains(err.Error(), "undone") {
		t.Fatalf("err = %v", err)
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); string(calls) != "stop peer\nrm peer\n" {
		t.Errorf("claude calls = %q, want the peer stopped and removed", calls)
	}
	if runs, _ := r.Store.ReadRuns(tk.ID); len(runs) != 0 {
		t.Errorf("no run line may stay: %+v", runs)
	}
	for _, p := range []string{be, fe} {
		out, _ := exec.Command("git", "-C", p, "worktree", "list").Output()
		branches, _ := exec.Command("git", "-C", p, "branch").Output()
		if strings.Count(string(out), "\n") != 1 || strings.Contains(string(branches), "field") {
			t.Errorf("%s still has the run's worktree or branch:\n%s%s", p, out, branches)
		}
	}
}
