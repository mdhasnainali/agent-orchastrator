// Package runner turns tasks into Claude sessions and back.
package runner

import (
	"errors"
	"fmt"
	"os"
	"time"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/task"
)

type Runner struct {
	Cfg    config.Config
	Store  task.Store
	Claude claudecli.Client
}

func New(cfg config.Config) Runner {
	return Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: cfg.ClaudePath}}
}

// Dir is the working directory of a task: its project path.
func (r Runner) Dir(t task.Task) (string, error) {
	p, ok := r.Cfg.Projects[t.Project]
	if !ok {
		return "", fmt.Errorf("task %s: project %q is not in %s", t.ID, t.Project, config.Path())
	}
	if st, err := os.Stat(p.Path); err != nil || !st.IsDir() {
		return "", fmt.Errorf("task %s: project path %s does not exist", t.ID, p.Path)
	}
	return p.Path, nil
}

// Spec builds the command input for run number n.
func (r Runner) Spec(t task.Task, n int, base string) claudecli.Spec {
	if t.BaseSession != "" {
		base = t.BaseSession
	}
	return claudecli.Spec{
		Name: t.SessionName(n), Prompt: t.Prompt, Model: t.Model, Effort: t.Effort,
		Permission: t.Permission, AllowedTools: t.AllowedTools, AddDirs: t.AddDirs,
		Isolate: t.Isolate, Start: t.Start, BaseSession: base,
	}
}

func live(s claudecli.Session) bool { return s.State == "working" || s.State == "blocked" }

// Run starts the task as a background session and records it in the runs file.
func (r Runner) Run(t task.Task, trigger string) (task.Run, error) {
	return r.RunFrom(t, trigger, "")
}

// RunFrom is Run, but with fork set to a session id it starts a fork of that session.
func (r Runner) RunFrom(t task.Task, trigger, fork string) (task.Run, error) {
	dir, err := r.Dir(t)
	if err != nil {
		return task.Run{}, err
	}
	sessions, err := r.Claude.Agents()
	if err != nil {
		return task.Run{}, err
	}
	n := 0
	for _, s := range sessions {
		if live(s) {
			n++
		}
	}
	if r.Cfg.MaxLiveSessions > 0 && n >= r.Cfg.MaxLiveSessions {
		return task.Run{}, fmt.Errorf("%d sessions are already working or blocked (max_live_sessions = %d)", n, r.Cfg.MaxLiveSessions)
	}
	runs, _ := r.Store.ReadRuns(t.ID)
	base := ""
	for _, x := range runs {
		if x.SessionID != "" {
			base = x.SessionID
		}
	}
	if fork != "" {
		t.Start, base, t.BaseSession = "fork", fork, ""
	}
	for _, s := range sessions {
		if s.SessionID == base && live(s) && t.Start == "resume" {
			return task.Run{}, errors.New("the base session is still working; use start: fork or wait")
		}
	}
	run := r.Store.NextRun(t.ID)
	spec := r.Spec(t, run, base)
	started := time.Now().Add(-2 * time.Second)
	if err := r.Claude.StartBackground(dir, spec); err != nil {
		return task.Run{}, err
	}
	s, err := r.find(spec.Name, dir, started)
	if err != nil {
		return task.Run{}, err
	}
	line := task.Run{Run: run, Trigger: trigger, SessionID: s.SessionID, ShortID: s.ID}
	return line, r.Store.AppendRun(t.ID, line)
}

// find looks for the new session by name, then by newest in the same folder.
func (r Runner) find(name, dir string, since time.Time) (claudecli.Session, error) {
	var found claudecli.Session
	for i := 0; i < 5; i++ {
		sessions, err := r.Claude.Agents()
		if err != nil {
			return found, err
		}
		for _, s := range sessions {
			if s.Name == name {
				return s, nil
			}
			if s.Kind == "background" && s.Cwd == dir && s.StartedAt >= since.UnixMilli() && s.StartedAt > found.StartedAt {
				found = s
			}
		}
		if found.ID != "" {
			return found, nil
		}
		time.Sleep(time.Second)
	}
	return found, errors.New("session started, but it is not in `claude agents --json`; the run was not recorded")
}

// SessionRow is a run joined with the live state.
type SessionRow struct {
	task.Run
	State string // working | blocked | done | failed | stopped | "chat only"
}

// Sessions joins the runs file with `claude agents --json --all`.
func (r Runner) Sessions(t task.Task) ([]SessionRow, error) {
	runs, err := r.Store.ReadRuns(t.ID)
	if err != nil {
		return nil, err
	}
	all, err := r.Claude.Agents()
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, s := range all {
		state[s.SessionID] = s.State
	}
	var rows []SessionRow
	for _, x := range runs {
		row := SessionRow{Run: x}
		switch {
		case x.Skipped != "":
			row.State = "skipped"
		case state[x.SessionID] != "":
			row.State = state[x.SessionID]
		default:
			row.State = "chat only"
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Pick finds the run to use: run number, or the latest one with a session.
func (r Runner) Pick(t task.Task, run int) (task.Run, error) {
	runs, err := r.Store.ReadRuns(t.ID)
	if err != nil {
		return task.Run{}, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].SessionID != "" && (run == 0 || runs[i].Run == run) {
			return runs[i], nil
		}
	}
	return task.Run{}, fmt.Errorf("task %s has no matching session; run it first", t.ID)
}
