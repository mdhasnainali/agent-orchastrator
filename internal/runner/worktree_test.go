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

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=a@b.c", "-c", "user.name=t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// cloneRepo makes a normal clone with one commit.
func cloneRepo(t *testing.T) string {
	dir := t.TempDir()
	git(t, dir, "init", "-b", "main")
	git(t, dir, "commit", "--allow-empty", "-m", "first")
	return dir
}

// bareProject makes <root>/.git (bare) and <root>/main (a worktree), like a worktrunk project.
func bareProject(t *testing.T) string {
	src, root := cloneRepo(t), t.TempDir()
	git(t, root, "clone", "--bare", src, ".git")
	git(t, root, "worktree", "add", filepath.Join(root, "main"), "main")
	return root
}

func TestDetectLayout(t *testing.T) {
	bare := bareProject(t)
	for path, want := range map[string]string{
		bare: LayoutBare, filepath.Join(bare, "main"): LayoutBare, cloneRepo(t): LayoutClone, t.TempDir(): "",
	} {
		if got := DetectLayout(path); got != want {
			t.Errorf("DetectLayout(%s) = %q, want %q", path, got, want)
		}
	}
}

// fake wt: `wt switch --create <branch> --no-cd --yes` makes <repo>/<branch>, like the worktrunk template does.
const fakeWt = `#!/bin/sh
git worktree add -b "$3" "$PWD/$3" >/dev/null 2>&1
`

// fake claude: `--bg --name N ...` records the session; `agents` lists the recorded ones.
const loggingClaude = `#!/bin/sh
case "$1" in
  agents)
    printf '['; sep=''
    while read -r name cwd; do
      printf '%s{"id":"%s","cwd":"%s","kind":"background","startedAt":9999999999999,"sessionId":"%s-full","name":"%s","state":"working"}' "$sep" "$name" "$cwd" "$name" "$name"
      sep=','
    done < "$FAKE_DIR/started"
    printf ']\n' ;;
  --bg) echo "$3 $PWD" >> "$FAKE_DIR/started"; echo "$PWD $*" >> "$FAKE_DIR/log"; echo started ;;
esac
`

func TestRunTwoReposInBareAndCloneLayouts(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "wt"), []byte(fakeWt), 0o755)
	os.WriteFile(filepath.Join(bin, "claude"), []byte(loggingClaude), 0o755)
	os.WriteFile(filepath.Join(bin, "started"), nil, 0o644)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DIR", bin)

	be, fe := bareProject(t), cloneRepo(t)
	be, _ = filepath.EvalSymlinks(be) // macOS: the temp folder /var is a link to /private/var, and git reports the real path
	cfg := config.Config{TasksDir: t.TempDir(), MaxLiveSessions: 3, Projects: map[string]config.Project{"abc": {Repos: map[string]config.Repo{
		"be": {Path: be}, "fe": {Path: fe, Prefix: "fe"}}}}}
	r := Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: filepath.Join(bin, "claude")}}
	tk := task.Task{Title: "Add login", Project: "abc", Repos: []string{"be", "fe"}, Prompt: "do it", Isolate: true, Enabled: true}
	if err := r.Store.Save(&tk); err != nil {
		t.Fatal(err)
	}
	lead, err := r.Run(tk, "manual")
	if err != nil {
		t.Fatal(err)
	}
	runs, _ := r.Store.ReadRuns(tk.ID)
	if len(runs) != 2 || runs[0].Repo != "fe" || runs[1].SessionID != lead.SessionID || lead.Repo != "be" {
		t.Fatalf("runs = %+v, lead = %+v: want fe first, lead be last", runs, lead)
	}
	hash := strings.TrimPrefix(lead.Name, "add-login-")
	if len(hash) != 4 || runs[0].Name != "fe-add-login-"+hash {
		t.Errorf("names = %q and %q: want add-login-<hash> and fe-add-login-<hash>", lead.Name, runs[0].Name)
	}
	if want := filepath.Join(be, lead.Name); lead.Dir != want {
		t.Errorf("be folder = %s, want %s", lead.Dir, want)
	}
	if want := filepath.Join(fe, ".claude", "worktrees", runs[0].Name); runs[0].Dir != want {
		t.Errorf("fe folder = %s, want %s", runs[0].Dir, want)
	}
	for _, dir := range []string{lead.Dir, runs[0].Dir} {
		if _, err := os.Stat(dir); err != nil {
			t.Error(err)
		}
	}
	log, _ := os.ReadFile(filepath.Join(bin, "log"))
	if !strings.Contains(string(log), "Do nothing until it sends you a message") || !strings.Contains(string(log), runs[0].Name+" (repo fe") {
		t.Errorf("prompts are wrong:\n%s", log)
	}
}

// fakeInit is a stand-in for claude: it leaves a mark in the folder it starts in.
const fakeInit = `#!/bin/sh
touch started-here
`

// useRealWt skips the test without wt, and keeps wt away from the user's own config.
func useRealWt(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("wt"); err != nil {
		t.Skip("wt (worktrunk) is not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	fake := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(fake, []byte(fakeInit), 0o755)
	return fake
}

func runSetup(t *testing.T, remote, dir, layout, claude string, clone bool) {
	t.Helper()
	cmd := SetupCommand(remote, dir, layout, claude, clone)
	cmd.Stdin = strings.NewReader("")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", layout, err, out)
	}
}

// A normal clone is just cloned.
func TestSetupCommandClone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "deep", "app")
	runSetup(t, cloneRepo(t), dir, LayoutClone, "", true)
	if got := DetectLayout(dir); got != LayoutClone {
		t.Errorf("DetectLayout = %q", got)
	}
}

// A new worktrunk repo is cloned bare, wt makes <folder>/main (not the hidden .git.main), and claude starts in it.
func TestSetupCommandWorktrunkRemote(t *testing.T) {
	claude := useRealWt(t)
	dir := filepath.Join(t.TempDir(), "app")
	runSetup(t, cloneRepo(t), dir, LayoutBare, claude, true)
	if got := DetectLayout(dir); got != LayoutBare {
		t.Errorf("DetectLayout = %q, want bare", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "main", "started-here")); err != nil {
		t.Errorf("claude must start in the new worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git.main")); err == nil {
		t.Error("the worktree must not be in the hidden .git.main folder")
	}
	// New branches of a run go next to it too.
	if got, err := NewWorktree(LayoutBare, dir, "add-login-a1b2"); err != nil || got != filepath.Join(dir, "add-login-a1b2") {
		t.Errorf("NewWorktree = %q, %v", got, err)
	}
}

// A worktrunk repo that is already on disk is not cloned: wt finds its worktree and claude starts there.
func TestSetupCommandWorktrunkLocal(t *testing.T) {
	claude := useRealWt(t)
	root := bareProject(t)
	runSetup(t, "", root, LayoutBare, claude, false)
	if _, err := os.Stat(filepath.Join(root, "main", "started-here")); err != nil {
		t.Errorf("claude must start in the main worktree: %v", err)
	}
}

func TestSetupCommandFailsOnBadURL(t *testing.T) {
	cmd := SetupCommand(filepath.Join(t.TempDir(), "nothing"), filepath.Join(t.TempDir(), "x"), LayoutClone, "", true)
	cmd.Stdin = strings.NewReader("\n") // the script waits for enter after an error
	if err := cmd.Run(); err == nil {
		t.Error("a missing source must fail")
	}
}
