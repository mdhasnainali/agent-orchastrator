package runner

import (
	"os"
	"path/filepath"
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
  --bg) touch "$state"; echo started ;;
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

func TestRunRefusesUnknownProject(t *testing.T) {
	r := Runner{Cfg: config.Config{}}
	if _, err := r.Run(task.Task{ID: "T1", Project: "nope"}, "manual"); err == nil {
		t.Fatal("expected error")
	}
}
