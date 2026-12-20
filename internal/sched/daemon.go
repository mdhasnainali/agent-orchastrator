package sched

import (
	"context"
	"fmt"
	"orch/internal/report"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/discord"
	"orch/internal/goal"
	"orch/internal/notify"
	"orch/internal/runner"
	"orch/internal/task"
	"orch/internal/transcript"
)

const (
	wakeEvery    = 30 * time.Second
	cleanupEvery = 24 * time.Hour
	failLimit    = 2
	startFailed  = "start failed: "
	busySkip     = "session busy"
	noSlot       = "no free session (max_live_sessions)"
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
	Reload  func() (config.Config, error) // reads the config again on every tick; nil keeps R as it is
	Discord *discord.Bot                  // nil: Discord is off
	Reply   func(sessionID string) string // Claude's last reply, for Discord
	prev    map[string]string             // session id -> state, for notifications
	waiting map[string]bool               // tasks that are due but wait for a free session
	seen    bool
	cleaned time.Time
	Log     func(format string, args ...any)
}

func New(r runner.Runner) *Daemon {
	reader := transcript.NewReader()
	reply := func(id string) string { use, _ := reader.Get(id); return use.Result }
	return &Daemon{R: r, Now: time.Now, Notify: notify.Send, Reply: reply, prev: map[string]string{}, waiting: map[string]bool{},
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
	if d.Reload != nil { // projects added while the daemon runs must be known here
		if cfg, err := d.Reload(); err != nil {
			d.Log("cannot read the config, using the old one: %v", err)
		} else {
			d.R = runner.New(cfg)
		}
	}
	tasks, _, err := d.R.Store.List()
	if err != nil {
		d.Log("cannot read tasks: %v", err)
		return
	}
	d.R.FinishPlans(tasks)
	agents, err := d.R.Claude.Agents()
	if err != nil {
		d.Log("cannot read Claude sessions: %v", err)
		return
	}
	state := map[string]string{}
	live := d.R.Working(agents)
	for _, s := range agents {
		state[s.SessionID] = s.State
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
			if d.waiting[t.ID] { // its time passed while every session slot was taken
				delete(d.waiting, t.ID)
				d.skip(t, noSlot)
			}
			continue
		}
		if why := d.R.Blocked(t, agents); why != "" { // a skip, not a failed start: it must not turn the schedule off
			d.skip(t, why)
			continue
		}
		need := max(len(t.Repos), 1) // one session per repo
		if max := d.R.Cfg.MaxLiveSessions; max > 0 && live+need > max {
			d.Log("%s is due, waiting: %d orch sessions working", t.ID, live)
			if !d.waiting[t.ID] {
				d.waiting[t.ID] = true
				msg := fmt.Sprintf("%s waits: %d orch sessions are working (max_live_sessions)", t.Title, live)
				d.Notify("orch · "+t.ID, msg)
				d.post(t, nil, msg)
			}
			continue
		}
		delete(d.waiting, t.ID)
		if t.Start == "resume" && baseBusy(runs, state) {
			d.skip(t, busySkip)
			continue
		}
		if _, err := d.R.Run(t, "schedule"); err != nil {
			d.skip(t, startFailed+firstLine(err.Error()))
			continue
		}
		live += need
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
			return isLive(claudecli.Session{State: state[runs[i].SessionID]})
		}
	}
	return false
}

// post sends text to the task's Discord thread, tagged "[T12 run 5]" (or "[T12]" when run is 0).
// post sends text about run r of task t (r may be nil) to Discord.
func (d *Daemon) post(t task.Task, r *task.Run, text string) {
	if d.Discord == nil {
		return
	}
	d.Discord.Post(discord.Route(d.R.Cfg, t, r), tagged(t, r, text))
}

func tagged(t task.Task, r *task.Run, text string) string {
	if r != nil && r.Run > 0 {
		return fmt.Sprintf("[%s run %d] %s", t.ID, r.Run, text)
	}
	return "[" + t.ID + "] " + text
}

// finished is what Discord gets from Claude's reply: for a finished task, only its report sections; else the
// whole reply. Long text goes as several messages (discord.Chunks).
func finished(t task.Task, state, reply string) string {
	summary, corners, heads := report.Parse(reply)
	if t.Tutor() || state != "done" || summary == "" {
		return reply
	}
	none := func(s string) string {
		if s == "" {
			return "- None"
		}
		return s
	}
	return "## Summary\n" + summary + "\n\n## Corner cases\n" + none(corners) + "\n\n## Heads up\n" + none(heads)
}

// waitingText is the message for a session that needs you: what changed, then Claude's last reply.
func (d *Daemon) waitingText(t task.Task, r task.Run) string {
	text := goal.Body(t, r, "needs you")
	if reply := d.lastReply(r.SessionID); reply != "" {
		text += "\n\n" + reply
	}
	return text
}

func (d *Daemon) lastReply(sessionID string) string {
	if d.Reply == nil {
		return ""
	}
	return d.Reply(sessionID)
}

// skip writes a line so the daemon does not try this tick again.
func (d *Daemon) skip(t task.Task, why string) {
	d.Log("%s skipped: %s", t.ID, why)
	d.Notify("orch · "+t.ID, t.Title+": scheduled run skipped: "+why)
	d.post(t, nil, t.Title+": scheduled run skipped: "+why)
	d.R.Store.AppendRun(t.ID, task.Run{At: d.Now().Format(time.RFC3339), Trigger: "schedule", Skipped: why})
}

// notifyChanges tells you when a session of a task becomes blocked, done or failed.
// The first snapshot sends nothing.
func (d *Daemon) notifyChanges(tasks []task.Task, state map[string]string) {
	for _, t := range tasks {
		runs, _ := d.R.Store.ReadRuns(t.ID)
		newest := map[string]int{} // session id -> its last run line; a continued session has several
		for i, r := range runs {
			newest[r.SessionID] = i
		}
		for i, r := range runs {
			if r.SessionID == "" || newest[r.SessionID] != i {
				continue
			}
			now, old := state[r.SessionID], d.prev[r.SessionID]
			d.prev[r.SessionID] = now
			if !d.seen && now == "blocked" { // waiting since before the daemon started: send it once
				text := d.waitingText(t, r)
				if !d.Discord.Sent(t.ID, tagged(t, &r, text)) {
					d.post(t, &r, text)
				}
				continue
			}
			if now == "done" { // every tick: Record skips a run it already has
				if err := report.Record(d.R.Cfg.TasksDir, t, r, d.lastReply); err != nil {
					d.Log("report %s: %v", t.ID, err)
				}
			}
			if !d.seen || now == "" || now == old {
				continue
			}
			if old == "" {
				d.post(t, &r, t.Title+": started")
			}
			if word := map[string]string{"blocked": "needs you", "done": "is ready", "failed": "failed"}[now]; word != "" {
				text := goal.Body(t, r, word)
				d.Notify("orch · "+t.ID, text)
				if reply := d.lastReply(r.SessionID); reply != "" && now != "failed" {
					text += "\n\n" + finished(t, now, reply)
				}
				d.post(t, &r, text)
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
		var since time.Time // a save (turning the schedule on again) starts the count from zero
		if st, err := os.Stat(t.Path); err == nil {
			since = st.ModTime()
		}
		fails := 0
		for i := len(runs) - 1; i >= 0 && fails < failLimit; i-- {
			r := runs[i]
			if r.Trigger != "schedule" {
				continue
			}
			at, _ := time.Parse(time.RFC3339, r.At)
			failed := state[r.SessionID] == "failed" || strings.HasPrefix(r.Skipped, startFailed)
			if !failed || at.Before(since) {
				break
			}
			fails++
		}
		if fails >= failLimit {
			cur, err := d.R.Store.Get(t.ID)
			if err == nil {
				cur.Enabled = false
				err = d.R.Store.Save(&cur)
			}
			if err != nil {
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
		newest := map[string]string{}
		for _, r := range runs {
			newest[r.SessionID] = r.At // the file is in time order
		}
		for _, r := range runs {
			s, ok := byID[r.SessionID]
			at, _ := time.Parse(time.RFC3339, newest[r.SessionID])
			if r.Trigger != "schedule" || !ok || isLive(s) || now.Sub(at) < time.Duration(days)*24*time.Hour {
				continue
			}
			if err := d.R.Claude.Rm(s.ID); err != nil {
				d.Log("cannot remove %s: %v", s.ID, err) // Claude refuses if the worktree has unpushed work
			}
		}
	}
}
