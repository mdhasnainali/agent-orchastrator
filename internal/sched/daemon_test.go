package sched

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/discord"
	"orch/internal/runner"
	"orch/internal/task"
)

const fake = `#!/bin/sh
f="$FAKE_DIR/agents.json"
case "$1" in
  agents) cat "$f" ;;
  --bg) n=$3
    echo "{\"id\":\"id-$n\",\"cwd\":\"$FAKE_CWD\",\"kind\":\"background\",\"startedAt\":9999999999999,\"sessionId\":\"sid-$n\",\"name\":\"$n\",\"state\":\"working\"}" >> "$FAKE_DIR/started"
    (echo '['; paste -sd, "$FAKE_DIR/started"; echo ']') > "$f" ;;
  rm) echo "$2" >> "$FAKE_DIR/removed" ;;
  *) exit 1 ;;
esac
`

type env struct {
	d       *Daemon
	dir     string
	notices []string
}

func setup(t *testing.T, agents string, maxLive int) *env {
	dir, proj := t.TempDir(), t.TempDir()
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte(fake), 0o755)
	os.WriteFile(filepath.Join(dir, "agents.json"), []byte(agents), 0o644)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_CWD", proj)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), MaxLiveSessions: maxLive, CleanupScheduledAfterDays: 7,
		Projects: map[string]config.Project{"p": {Path: proj}}}
	e := &env{dir: dir}
	e.d = New(runner.Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: bin}})
	e.d.Log = func(string, ...any) {}
	e.d.Notify = func(title, body string) { e.notices = append(e.notices, title+": "+body) }
	return e
}

func (e *env) add(t *testing.T, tk task.Task) task.Task {
	tk.Project, tk.Prompt, tk.Isolate, tk.Enabled = "p", "hi", true, true
	if err := e.d.R.Store.Save(&tk); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(tk.Path, old, old)
	return tk
}

func TestStartsOncePerMinute(t *testing.T) {
	e := setup(t, "[]", 3)
	tk := e.add(t, task.Task{Title: "Every minute", Schedule: "* * * * *"})
	e.d.Tick()
	e.d.Tick()
	if runs, _ := e.d.R.Store.ReadRuns(tk.ID); len(runs) != 1 || runs[0].Trigger != "schedule" {
		t.Fatalf("runs = %+v", runs)
	}
}

// busyOrch adds a task whose session x already runs, so it takes a slot.
func busyOrch(t *testing.T, e *env) {
	other := e.add(t, task.Task{Title: "Busy", Schedule: "0 0 1 1 *"})
	e.d.R.Store.AppendRun(other.ID, task.Run{At: time.Now().Add(-time.Hour).Format(time.RFC3339), Run: 1, Trigger: "manual", SessionID: "x", ShortID: "a"})
}

// Only orch's own working sessions take a slot: waiting ones and other Claude sessions do not.
func TestLiveCapWaits(t *testing.T) {
	e := setup(t, `[{"id":"a","sessionId":"x","state":"working"},{"id":"b","sessionId":"y","state":"working"},{"id":"c","sessionId":"z","state":"blocked"}]`, 1)
	busyOrch(t, e)
	tk := e.add(t, task.Task{Title: "Waits", Schedule: "* * * * *"})
	e.d.Tick()
	if runs, _ := e.d.R.Store.ReadRuns(tk.ID); len(runs) != 0 {
		t.Fatalf("started over the cap: %+v", runs)
	}
	free := setup(t, `[{"id":"b","sessionId":"y","state":"working"},{"id":"c","sessionId":"z","state":"blocked"}]`, 1)
	tk = free.add(t, task.Task{Title: "Starts", Schedule: "* * * * *"})
	free.d.Tick()
	if runs, _ := free.d.R.Store.ReadRuns(tk.ID); len(runs) != 1 {
		t.Fatalf("a session orch did not start, or one that waits, must not block a run: %+v", runs)
	}
}

// A base session that works or waits for you is a skip, never a failed start.
func TestResumeSkippedWhileBaseLive(t *testing.T) {
	for _, state := range []string{"working", "blocked"} {
		e := setup(t, `[{"id":"a","sessionId":"base","state":"`+state+`"}]`, 5)
		tk := e.add(t, task.Task{Title: "Resumes", Schedule: "* * * * *", Start: "resume"})
		e.d.R.Store.AppendRun(tk.ID, task.Run{At: time.Now().Add(-time.Hour).Format(time.RFC3339), Run: 1, Trigger: "manual", SessionID: "base", ShortID: "a"})
		e.d.Tick()
		runs, _ := e.d.R.Store.ReadRuns(tk.ID)
		if len(runs) != 2 || runs[1].Skipped != busySkip {
			t.Fatalf("%s: runs = %+v", state, runs)
		}
	}
}

// A run needs one free slot per repo: too few is a wait, not a start.
func TestLiveCapCountsRepos(t *testing.T) {
	e := setup(t, `[{"id":"a","sessionId":"x","state":"working"}]`, 2)
	busyOrch(t, e)
	tk := e.add(t, task.Task{Title: "Two repos", Schedule: "* * * * *", Repos: []string{"a", "b"}})
	e.d.Tick()
	if runs, _ := e.d.R.Store.ReadRuns(tk.ID); len(runs) != 0 {
		t.Fatalf("a 2-repo run must wait with 1 of 2 slots free: %+v", runs)
	}
}

func TestTwoFailuresTurnScheduleOff(t *testing.T) {
	e := setup(t, `[{"id":"a","sessionId":"s1","state":"failed"},{"id":"b","sessionId":"s2","state":"failed"}]`, 5)
	tk := e.add(t, task.Task{Title: "Breaks", Schedule: "0 0 1 1 *"})
	for i, id := range []string{"s1", "s2"} {
		e.d.R.Store.AppendRun(tk.ID, task.Run{At: time.Now().Add(-30 * time.Minute).Format(time.RFC3339), Run: i + 1, Trigger: "schedule", SessionID: id, ShortID: id})
	}
	e.d.Tick()
	got, _ := e.d.R.Store.Get(tk.ID)
	if got.Enabled || len(e.notices) != 1 || !strings.Contains(e.notices[0], "turned off") {
		t.Fatalf("enabled=%v notices=%v", got.Enabled, e.notices)
	}
	got.Enabled = true // you turn the schedule on again: the old failures no longer count
	e.d.R.Store.Save(&got)
	e.d.Tick()
	if got, _ = e.d.R.Store.Get(tk.ID); !got.Enabled {
		t.Fatal("a schedule that was turned on again must stay on")
	}
}

// A due task that finds every slot taken tells you once, and leaves a skipped line when its time has passed.
func TestLiveCapTellsAndSkips(t *testing.T) {
	e := setup(t, `[{"id":"a","sessionId":"x","state":"working"}]`, 1)
	busyOrch(t, e)
	tk := e.add(t, task.Task{Title: "Waits", Schedule: "* * * * *"})
	e.d.Tick()
	e.d.Tick()
	if len(e.notices) != 1 || !strings.Contains(e.notices[0], "waits") {
		t.Fatalf("notices = %v", e.notices)
	}
	e.d.Now = func() time.Time { return time.Now().Add(10 * time.Minute).Truncate(time.Minute).Add(150 * time.Second) }
	tk.Schedule = "0 0 1 1 *" // not due any more
	e.d.R.Store.Save(&tk)
	e.d.Tick()
	if runs, _ := e.d.R.Store.ReadRuns(tk.ID); len(runs) != 1 || runs[0].Skipped != noSlot {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestCleanupRemovesOldFinishedScheduled(t *testing.T) {
	e := setup(t, `[{"id":"old","sessionId":"s1","state":"done"},{"id":"new","sessionId":"s2","state":"done"},{"id":"used","sessionId":"s3","state":"done"}]`, 5)
	tk := e.add(t, task.Task{Title: "Clean", Schedule: "0 0 1 1 *"})
	week := time.Now().Add(-8 * 24 * time.Hour).Format(time.RFC3339)
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: week, Run: 1, Trigger: "schedule", SessionID: "s1", ShortID: "old"})
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: time.Now().Format(time.RFC3339), Run: 2, Trigger: "schedule", SessionID: "s2", ShortID: "new"})
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: week, Run: 3, Trigger: "schedule", SessionID: "s3", ShortID: "used"})
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: time.Now().Format(time.RFC3339), Run: 4, Trigger: "tweak", SessionID: "s3", ShortID: "used"}) // continued today
	e.d.Tick()
	data, _ := os.ReadFile(filepath.Join(e.dir, "removed"))
	if strings.TrimSpace(string(data)) != "old" {
		t.Fatalf("removed = %q", data)
	}
}

func TestSecondDaemonCannotLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.lock")
	first, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := Lock(path); err == nil {
		t.Fatal("second lock must fail")
	}
}

// Discord gets "started" when a session appears, then the state change with Claude's last reply, in the task's thread.
func TestPostsToDiscord(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/threads") {
			w.Write([]byte(`{"id":"th1"}`))
			return
		}
		var body struct{ Content string }
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, r.URL.Path+" "+body.Content)
		mu.Unlock()
		w.Write([]byte(`{"id":"m"}`))
	}))
	defer server.Close()
	e := setup(t, `[]`, 5)
	e.d.R.Cfg.Discord.DefaultChannel = "chan"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bot := &discord.Bot{Token: "x", API: server.URL, State: filepath.Join(e.dir, "discord.json"), HTTP: server.Client(), Log: func(string, ...any) {}}
	bot.Start(ctx)
	e.d.Discord = bot
	e.d.Reply = func(string) string { return "Question 1: why?" }
	tk := e.add(t, task.Task{Title: "Quiz", Schedule: "* * * * *"})
	e.d.Tick() // starts the run
	e.d.Tick() // sees the new session
	agents := filepath.Join(e.dir, "agents.json")
	data, _ := os.ReadFile(agents)
	os.WriteFile(agents, []byte(strings.ReplaceAll(string(data), `"working"`, `"done"`)), 0o644)
	e.d.Tick()
	want := []string{"/channels/th1/messages [" + tk.ID + " run 1] Quiz: started",
		"/channels/th1/messages [" + tk.ID + " run 1] Quiz run 1 is ready\n\nQuestion 1: why?"}
	for wait := 0; wait < 100; wait++ {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n >= len(want) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Fatalf("sent:\n%s\nwant:\n%s", strings.Join(sent, "\n"), strings.Join(want, "\n"))
	}
}

// A session that a reply continued is reported under its newest run number.
func TestContinuedSessionUsesNewestRun(t *testing.T) {
	e := setup(t, `[{"id":"a","sessionId":"s1","state":"working"}]`, 5)
	tk := e.add(t, task.Task{Title: "Quiz"})
	at := time.Now().Add(-time.Minute).Format(time.RFC3339)
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: at, Run: 1, Trigger: "manual", SessionID: "s1", ShortID: "a"})
	e.d.R.Store.AppendRun(tk.ID, task.Run{At: at, Run: 2, Trigger: "continue", SessionID: "s1", ShortID: "a"})
	e.d.Tick()
	os.WriteFile(filepath.Join(e.dir, "agents.json"), []byte(`[{"id":"a","sessionId":"s1","state":"done"}]`), 0o644)
	e.d.Tick()
	if len(e.notices) != 1 || !strings.Contains(e.notices[0], "Quiz run 2 is ready") {
		t.Fatalf("notices = %v", e.notices)
	}
}

// A session that already needs you when the daemon starts is sent once; a restart does not send it again.
func TestWaitingSessionSentOnStart(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/threads") {
			w.Write([]byte(`{"id":"th1"}`))
			return
		}
		var body struct{ Content string }
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body.Content)
		mu.Unlock()
		w.Write([]byte(`{"id":"m"}`))
	}))
	defer server.Close()
	e := setup(t, `[]`, 5)
	e.d.R.Cfg.Discord.DefaultChannel = "chan"
	tk := e.add(t, task.Task{Title: "Quiz", Schedule: "* * * * *"})
	e.d.Tick() // starts the run, with no bot
	agents := filepath.Join(e.dir, "agents.json")
	data, _ := os.ReadFile(agents)
	os.WriteFile(agents, []byte(strings.ReplaceAll(string(data), `"working"`, `"blocked"`)), 0o644)
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(sent) }
	state := filepath.Join(e.dir, "discord.json")
	for start := 0; start < 2; start++ { // two daemon starts
		ctx, cancel := context.WithCancel(context.Background())
		bot := &discord.Bot{Token: "x", API: server.URL, State: state, HTTP: server.Client(), Log: func(string, ...any) {}}
		bot.Start(ctx)
		d := New(e.d.R)
		d.Log, d.Notify, d.Discord = e.d.Log, e.d.Notify, bot
		d.Reply = func(string) string { return "Q1: why?" }
		d.Tick()
		for wait := 0; wait < 100 && count() < 1; wait++ {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	}
	mu.Lock()
	defer mu.Unlock()
	want := "[" + tk.ID + " run 1] Quiz run 1 needs you\n\nQ1: why?"
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("sent %q, want once %q", sent, want)
	}
}

// A finished task sends only its report sections to Discord; a reply without them is sent whole.
func TestFinishedSendsReport(t *testing.T) {
	reply := strings.Repeat("long work log\n", 300) + "## Summary\nA new adapter now owns retries.\n\n## Heads up\n- Not tried on macOS."
	got := finished(task.Task{}, "done", reply)
	if strings.Contains(got, "long work log") || !strings.Contains(got, "## Summary\nA new adapter") ||
		!strings.Contains(got, "## Corner cases\n- None") || !strings.Contains(got, "macOS") {
		t.Fatalf("got:\n%s", got)
	}
	if finished(task.Task{Kind: "goal"}, "done", reply) != reply || finished(task.Task{}, "blocked", reply) != reply {
		t.Error("goals and questions keep the whole reply")
	}
}

// A goal never starts a second session: not while its plan is open, and not while its last session is live.
// It is a skip, so the schedule stays on.
func TestGoalWaitsForPlanAndOpenSession(t *testing.T) {
	e := setup(t, `[{"id":"g1","sessionId":"sid-g1","state":"blocked"}]`, 3)
	folder := t.TempDir()
	g := e.add(t, task.Task{Title: "Book", Kind: "goal", Schedule: "* * * * *"})
	g.Project, g.Dir = "", folder
	e.d.R.Store.Save(&g)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(g.Path, old, old)
	plan := task.Task{Title: "Plan · Book", Kind: "plan", Goal: g.ID, Dir: folder, Prompt: "p", Enabled: true}
	e.d.R.Store.Save(&plan)

	e.d.Tick()
	runs, _ := e.d.R.Store.ReadRuns(g.ID)
	if len(runs) != 1 || !strings.Contains(runs[0].Skipped, "no plan yet") {
		t.Fatalf("no plan: want one skip, got %+v", runs)
	}

	os.WriteFile(filepath.Join(folder, "PLAN.md"), []byte("- [ ] 01 Intro\n"), 0o644)
	e.d.R.Store.AppendRun(g.ID, task.Run{At: time.Now().Add(-time.Hour).Format(time.RFC3339), Run: 1, Trigger: "manual", SessionID: "sid-g1"})
	e.d.Now = func() time.Time { return time.Now().Add(time.Minute) } // the next tick of the schedule
	e.d.Tick()
	runs, _ = e.d.R.Store.ReadRuns(g.ID)
	if last := runs[len(runs)-1]; !strings.Contains(last.Skipped, "still open") {
		t.Fatalf("open session: want a skip, got %+v", last)
	}
	if cur, _ := e.d.R.Store.Get(g.ID); !cur.Enabled {
		t.Error("a skip must not turn the schedule off")
	}
}
