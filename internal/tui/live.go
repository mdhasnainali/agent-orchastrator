package tui

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"orch/internal/notify"
	"orch/internal/runner"
	"orch/internal/sched"
	"orch/internal/task"
	"orch/internal/tui/ui"
	"orch/internal/vault"
)

// Live connects the screens to real tasks and sessions.
type Live struct {
	R    runner.Runner
	Self string // path of this program, used to open the form
}

type loadedMsg struct {
	snap   Snapshot
	err    error
	daemon bool
}
type pollMsg struct{}
type logMsg struct {
	id    string
	lines []string
}
type actionMsg struct {
	toast string
	err   error
}
type reloadMsg struct{ err error }

// NewLive builds the app with real data.
func NewLive(l Live) *App {
	a := New(true)
	a.live, a.logs, a.prevState = &l, map[string][]string{}, map[string]ui.State{}
	return a
}

func (a *App) pollEvery() time.Duration {
	if a.still {
		return 5 * time.Second
	}
	return 2 * time.Second
}

func (a *App) pollTick() tea.Cmd {
	return tea.Tick(a.pollEvery(), func(time.Time) tea.Msg { return pollMsg{} })
}

func (a *App) load() tea.Cmd {
	l := a.live
	return func() tea.Msg {
		tasks, bad, err := l.R.Store.List()
		if err != nil {
			return loadedMsg{err: err}
		}
		agents, err := l.R.Claude.Agents()
		snap := Build(tasks, func(id string) []task.Run { r, _ := l.R.Store.ReadRuns(id); return r }, agents, time.Now())
		snap.Bad = bad
		now := time.Now()
		var items []vault.Item
		if root := l.R.Cfg.Vault.Path; root != "" { // read only the vault folder you set in config.yaml
			snap.VaultOn = true
			items = vault.Open(vault.Items(root, now))
			snap.Tracks, snap.Warn = vault.Tracks(root), vault.Warnings(root, now)
		}
		y, mo, d := now.Date()
		snap.Cal = Calendar(tasks, items, time.Date(y, mo, d, 0, 0, 0, 0, time.Local), 14)
		return loadedMsg{snap: snap, err: err, daemon: sched.Running()}
	}
}

func (a *App) apply(m loadedMsg) {
	if m.err != nil {
		a.fail, a.banner = "", 2
		a.errText = m.err.Error()
		return
	}
	if a.banner == 2 {
		a.banner = 0
	}
	a.daemon = m.daemon
	if !m.daemon { // the daemon sends them when it runs, so you never get two
		a.notifyChanges(m.snap)
	}
	a.tasks, a.rows, a.src, a.nextRun = m.snap.Tasks, m.snap.Rows, m.snap.Src, m.snap.Next
	a.loaded = true
	a.snap = m.snap
	if a.banner == 1 && m.daemon {
		a.banner = 0
	}
	if a.banner == 0 && !a.dismissed && !m.daemon {
		for _, t := range a.src {
			if t.Enabled && (t.Schedule != "" || t.At != "") {
				a.banner = 1
			}
		}
	}
	a.homeCur = clamp(a.homeCur, len(a.visibleRows()))
	a.taskCur = clamp(a.taskCur, len(a.visibleTasks()))
}

// notifyChanges sends a notification when a task's session turns blocked, done or failed.
func (a *App) notifyChanges(s Snapshot) {
	for i, t := range s.Tasks {
		if i >= len(s.Src) {
			break
		}
		for _, x := range t.Sessions {
			prev, seen := a.prevState[x.Session]
			a.prevState[x.Session] = x.State
			if !a.loaded || !seen || prev == x.State {
				continue
			}
			word := map[ui.State]string{ui.Needs: "needs you", ui.Ready: "is ready", ui.Failed: "failed"}[x.State]
			if word != "" {
				notify.Send("orch · "+t.ID, fmt.Sprintf("%s run %d %s", t.Title, x.Run, word))
			}
		}
	}
}

// logOf is the text to show for a session.
func (a *App) logOf(s Sess) []string {
	switch {
	case a.live == nil:
		return s.Log
	case s.Hand:
		return []string{"Started by hand in another terminal.", "orch cannot show its output."}
	case s.ID == "":
		return []string{"Chat closed. Press enter to open it."}
	}
	if l, ok := a.logs[s.ID]; ok {
		return l
	}
	return []string{"Loading…"}
}

// wantLog is the session whose output is on screen.
func (a *App) wantLog() string {
	if a.live == nil || a.tab > 1 {
		return ""
	}
	t, s, ok := a.current()
	if a.mode == mWatch {
		t, s, ok = a.watchT, a.watchS, true
	}
	if !ok || t >= len(a.tasks) || s >= len(a.tasks[t].Sessions) || a.tasks[t].Sessions[s].Hand {
		return ""
	}
	return a.tasks[t].Sessions[s].ID
}

func (a *App) fetchLog() tea.Cmd {
	id := a.wantLog()
	if id == "" {
		return nil
	}
	l := a.live
	return func() tea.Msg {
		out, _ := l.R.Claude.Logs(id)
		lines := strings.Split(strings.TrimRight(out, "\n \t"), "\n")
		return logMsg{id, lines[max(len(lines)-300, 0):]}
	}
}

// act runs fn in the background and shows its result as a toast.
func (a *App) act(start string, fn func() (string, error)) tea.Cmd {
	return tea.Batch(a.setToast(start), func() tea.Msg {
		msg, err := fn()
		return actionMsg{msg, err}
	})
}

func (a *App) attach(t, s int) tea.Cmd {
	sess := a.tasks[t].Sessions[s]
	if sess.Hand {
		return a.setToast("Started by hand in another terminal. Open it there.")
	}
	args := []string{"--resume", sess.Session}
	if sess.ID != "" {
		args = []string{"attach", sess.ID}
	}
	cmd := a.live.R.Claude.Interactive(args...)
	if t < len(a.src) {
		if dir, err := a.live.R.Dir(a.src[t]); err == nil {
			cmd.Dir = dir
		}
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return reloadMsg{err} })
}

func (a *App) openForm(args ...string) tea.Cmd {
	return tea.ExecProcess(exec.Command(a.live.Self, args...), func(err error) tea.Msg { return reloadMsg{err} })
}

// liveKey handles the actions that need real data. handled=false falls back to the shared keys.
func (a *App) liveKey(m tea.KeyPressMsg, t, s int, ok bool) (tea.Cmd, bool) {
	is := func(id string) bool { return a.is(m, id) }
	isTask := t < len(a.src) && len(a.tasks) > 0
	R := a.live.R
	switch {
	case is("run"):
		if !isTask {
			return a.setToast("Only tasks can run. This session was started by hand."), true
		}
		tk := a.src[t]
		return a.act("Starting "+tk.ID+"…", func() (string, error) {
			run, err := R.Run(tk, "manual")
			return fmt.Sprintf("Started %s run %d · %s · %s", tk.ID, run.Run, orDefault(tk.Model), orDefault(tk.Effort)), err
		}), true
	case is("fork") && a.tab == 1 && ok && isTask && a.tasks[t].Sessions[s].Session != "":
		tk, base := a.src[t], a.tasks[t].Sessions[s].Session
		return a.act("Forking…", func() (string, error) {
			run, err := R.RunFrom(tk, "manual", base)
			return fmt.Sprintf("Started %s run %d as a fork", tk.ID, run.Run), err
		}), true
	case is("enter"):
		if len(a.tasks) == 0 {
			return nil, true
		}
		if !ok { // an Upcoming row: open the task
			for n, i := range a.visibleTasks() {
				if i == t {
					a.goTab(1)
					a.taskCur = n
				}
			}
			return nil, true
		}
		return a.attach(t, s), true
	case is("done") && a.tab == 1 && isTask:
		tk := a.src[t]
		return a.act("", func() (string, error) {
			tk.Status = map[bool]string{true: "todo", false: "done"}[tk.Status == "done"]
			return "Marked " + tk.ID + " " + tk.Status, R.Store.Save(&tk)
		}), true
	case is("edit") && a.tab == 1 && isTask:
		return a.openForm("task", "edit", a.src[t].ID), true
	}
	return nil, false
}

// stop stops the session under the cursor.
func (a *App) stop() tea.Cmd {
	t, s, ok := a.current()
	if !ok || a.tasks[t].Sessions[s].ID == "" {
		return a.setToast("Nothing to stop.")
	}
	id, name := a.tasks[t].Sessions[s].ID, a.tasks[t].ID
	return a.act("", func() (string, error) { return "Stopped " + name, a.live.R.Claude.Stop(id) })
}

func (a *App) linkView(h int) string {
	var lines []string
	for i, t := range a.src {
		mark := " "
		if i == a.linkCur {
			mark = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
		}
		lines = append(lines, mark+a.p.Fg(a.p.T.Secondary).Bold(true).Render(t.ID)+" "+a.p.Plain(t.Title))
	}
	lines = append(lines, "", a.p.Muted("enter links · esc cancels"))
	return a.p.Popup("Link this session to a task", window(lines, a.linkCur, max(h-6, 3)), a.w, h, min(a.w, 56))
}

// linkKey picks the task for a hand-started session and writes a "linked" line to its runs file.
func (a *App) linkKey(m tea.KeyPressMsg) tea.Cmd {
	switch m.String() {
	case "esc":
		a.overlay = oNone
	case "up", "k":
		a.linkCur = clamp(a.linkCur-1, len(a.src))
	case "down", "j":
		a.linkCur = clamp(a.linkCur+1, len(a.src))
	case "enter":
		a.overlay = oNone
		t, s, ok := a.current()
		if !ok || !a.tasks[t].Hand {
			return nil
		}
		sess, target, store := a.tasks[t].Sessions[s], a.src[clamp(a.linkCur, len(a.src))], a.live.R.Store
		return a.act("", func() (string, error) {
			run := task.Run{Run: store.NextRun(target.ID), Trigger: "linked", SessionID: sess.Session, ShortID: sess.ID}
			return "Linked to " + target.ID + " as run " + fmt.Sprint(run.Run), store.AppendRun(target.ID, run)
		})
	}
	return nil
}
