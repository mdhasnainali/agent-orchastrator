package sched

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/notify"
	"orch/internal/runner"
	"orch/internal/task"
)

const (
	wakeEvery    = 30 * time.Second
	cleanupEvery = 24 * time.Hour
	failLimit    = 2
	startFailed  = "start failed: "
	busySkip     = "session busy"
)

// LockPath is the file the daemon locks, so only one daemon runs.
func LockPath() string { return filepath.Join(config.DataDir(), "daemon.lock") }

// Lock takes the daemon lock without waiting. The caller keeps the file open.
func Lock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Running tells whether a daemon holds the lock.
func Running() bool {
	f, err := Lock(LockPath())
	if err != nil {
		return true
	}
	f.Close()
	return false
}

// Daemon starts due tasks, sends notifications and cleans up.
type Daemon struct {
	R       runner.Runner
	Now     func() time.Time
	Notify  func(title, body string)
	prev    map[string]string // session id -> state, for notifications
	seen    bool
	cleaned time.Time
	Log     func(format string, args ...any)
}

func New(r runner.Runner) *Daemon {
	return &Daemon{R: r, Now: time.Now, Notify: notify.Send, prev: map[string]string{},
		Log: func(f string, a ...any) { fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+f+"\n", a...) }}
}

// Loop wakes every 30 seconds until ctx ends.
func (d *Daemon) Loop(ctx context.Context) {
	d.Tick()
	t := time.NewTicker(wakeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.Tick()
		}
	}
}

func isLive(s claudecli.Session) bool { return s.State == "working" || s.State == "blocked" }

// Tick does one wake-up.
func (d *Daemon) Tick() {
	now := d.Now()
	tasks, _, err := d.R.Store.List()
	if err != nil {
		d.Log("cannot read tasks: %v", err)
		return
	}
	agents, err := d.R.Claude.Agents()
	if err != nil {
		d.Log("cannot read Claude sessions: %v", err)
		return
	}
	state := map[string]string{}
	live := 0
	for _, s := range agents {
		state[s.SessionID] = s.State
		if isLive(s) {
			live++
		}
	}
	d.notifyChanges(tasks, state)
	d.switchOffFailing(tasks, state)
	for _, t := range tasks {
		runs, _ := d.R.Store.ReadRuns(t.ID)
		since := time.Time{}
		if st, err := os.Stat(t.Path); err == nil {
			since = st.ModTime()
		}
		due, err := Due(t, runs, since, now)
		if err != nil {
			d.Log("%s: %v", t.ID, err)
			continue
		}
		if !due {
			continue
		}
		if max := d.R.Cfg.MaxLiveSessions; max > 0 && live >= max {
			d.Log("%s is due, waiting: %d live sessions", t.ID, live)
			break
		}
		if t.Start == "resume" && baseBusy(runs, state) {
			d.skip(t, busySkip)
			continue
		}
		if _, err := d.R.Run(t, "schedule"); err != nil {
			d.skip(t, startFailed+firstLine(err.Error()))
			continue
		}
		live++
		d.Log("started %s", t.ID)
	}
	if now.Sub(d.cleaned) >= cleanupEvery {
		d.cleaned = now
		d.cleanup(tasks, agents, now)
	}
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

func baseBusy(runs []task.Run, state map[string]string) bool {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].SessionID != "" {
			return state[runs[i].SessionID] == "working"
		}
	}
	return false
}

// skip writes a line so the daemon does not try this tick again.
func (d *Daemon) skip(t task.Task, why string) {
	d.Log("%s skipped: %s", t.ID, why)
	d.R.Store.AppendRun(t.ID, task.Run{At: d.Now().Format(time.RFC3339), Trigger: "schedule", Skipped: why})
}

// notifyChanges tells you when a session of a task becomes blocked, done or failed.
// The first snapshot sends nothing.
func (d *Daemon) notifyChanges(tasks []task.Task, state map[string]string) {
	for _, t := range tasks {
		runs, _ := d.R.Store.ReadRuns(t.ID)
		for _, r := range runs {
			if r.SessionID == "" {
				continue
			}
			now, old := state[r.SessionID], d.prev[r.SessionID]
			d.prev[r.SessionID] = now
			if !d.seen || now == "" || now == old {
				continue
			}
			if word := map[string]string{"blocked": "needs you", "done": "is ready", "failed": "failed"}[now]; word != "" {
				d.Notify("orch · "+t.ID, fmt.Sprintf("%s run %d %s", t.Title, r.Run, word))
			}
		}
	}
	d.seen = true
}

// switchOffFailing turns a schedule off after two failed scheduled runs in a row.
func (d *Daemon) switchOffFailing(tasks []task.Task, state map[string]string) {
	for _, t := range tasks {
		if !t.Enabled || t.Schedule == "" {
			continue
		}
		runs, _ := d.R.Store.ReadRuns(t.ID)
		fails := 0
		for i := len(runs) - 1; i >= 0 && fails < failLimit; i-- {
			r := runs[i]
			if r.Trigger != "schedule" {
				continue
			}
			failed := state[r.SessionID] == "failed" || strings.HasPrefix(r.Skipped, startFailed)
			if !failed {
				break
			}
			fails++
		}
		if fails >= failLimit {
			t.Enabled = false
			if err := d.R.Store.Save(&t); err != nil {
				d.Log("%s: cannot turn off schedule: %v", t.ID, err)
				continue
			}
			d.Log("%s: schedule turned off after %d failed runs", t.ID, fails)
			d.Notify("orch · "+t.ID, t.Title+": schedule turned off after 2 failed runs")
		}
	}
}

// cleanup removes old finished scheduled sessions from Claude's list. The chat stays.
func (d *Daemon) cleanup(tasks []task.Task, agents []claudecli.Session, now time.Time) {
	days := d.R.Cfg.CleanupScheduledAfterDays
	if days <= 0 {
		return
	}
	byID := map[string]claudecli.Session{}
	for _, s := range agents {
		byID[s.SessionID] = s
	}
	for _, t := range tasks {
		runs, _ := d.R.Store.ReadRuns(t.ID)
		for _, r := range runs {
			s, ok := byID[r.SessionID]
			at, _ := time.Parse(time.RFC3339, r.At)
			if r.Trigger != "schedule" || !ok || isLive(s) || now.Sub(at) < time.Duration(days)*24*time.Hour {
				continue
			}
			if err := d.R.Claude.Rm(s.ID); err != nil {
				d.Log("cannot remove %s: %v", s.ID, err) // Claude refuses if the worktree has unpushed work
			}
		}
	}
}
