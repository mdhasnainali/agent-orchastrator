package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/goal"
	"orch/internal/notify"
	"orch/internal/report"
	"orch/internal/runner"
	"orch/internal/sched"
	"orch/internal/task"
	"orch/internal/transcript"
	"orch/internal/tui/ui"
)

// Live connects the screens to real tasks and sessions.
type Live struct {
	R      runner.Runner
	Usage  *transcript.Reader // reads the session files; NewLive makes one when it is nil
	Open   *task.Task         // open the task form at start: a new task (empty ID) or the one to edit
	Only   bool               // quit when the form is done (`orch task new`)
	OnDone func(string)       // called with the result line when Only is set
}

type loadedMsg struct {
	snap   Snapshot
	err    error
	fatal  bool // the tasks folder cannot be read: there is nothing to show
	daemon bool
}
type pollMsg struct{}
type logMsg struct {
	id    string
	lines []string
}
type actionMsg struct {
	trust *task.Task // the run failed because Claude does not trust the folder: offer to fix it, then run this
	toast string
	err   error
	form  *formUI   // set when a save failed: the form to open again
	goal  *projEdit // the same for the goal form
}
type reloadMsg struct{ err error }

// NewLive builds the app with real data.
func NewLive(l Live) *App {
	a := New(true)
	if l.Usage == nil {
		l.Usage = transcript.NewReader()
	}
	a.live, a.logs, a.prevState = &l, map[string][]string{}, map[string]ui.State{}
	a.usage, a.nofile = map[string]transcript.Usage{}, map[string]bool{}
	a.p.ASCII = a.p.ASCII || l.R.Cfg.Icons == "ascii"
	a.still = a.still || l.R.Cfg.ReduceMotion
	if l.Open != nil {
		a.openTaskForm(*l.Open, l.Open.ID != "")
	}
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

// load reads tasks and sessions in the background. One load runs at a time.
func (a *App) load() tea.Cmd {
	if a.loading && time.Since(a.lastLoad) < 40*time.Second { // longer than a claude call can take
		a.reload = true
		return nil
	}
	a.loading, a.lastLoad = true, time.Now()
	l := a.live
	return func() tea.Msg {
		tasks, bad, err := l.R.Store.List()
		if err != nil {
			return loadedMsg{err: err, fatal: true}
		}
		l.R.FinishPlans(tasks)
		agents, err := l.R.Claude.Agents()
		snap := Build(tasks, func(id string) []task.Run { r, _ := l.R.Store.ReadRuns(id); return r }, agents, time.Now())
		snap.Bad = bad
		snap.Goals = map[string]goal.State{}
		for _, t := range tasks {
			if t.Kind == "goal" {
				snap.Goals[t.ID] = goal.Read(config.ExpandHome(t.Dir))
			}
		}
		daemon := sched.Running()
		if !daemon && l.Usage != nil { // the daemon writes reports when it runs
			recordReports(l, tasks, agents)
		}
		return loadedMsg{snap: snap, err: err, daemon: daemon}
	}
}

func (a *App) apply(m loadedMsg) {
	a.errTasks = m.fatal
	if m.err != nil {
		a.errText = m.err.Error()
		if a.errText != a.errHidden { // an error you dismissed stays away until it changes
			a.fail, a.banner = "", 2
		}
		if m.fatal || a.loaded { // keep what is on screen; a first load still shows the tasks
			return
		}
	} else {
		a.errHidden = ""
		if a.banner == 2 {
			a.banner = 0
		}
	}
	a.daemon = m.daemon
	if !m.daemon && m.err == nil { // the daemon sends them when it runs, so you never get two
		a.notifyChanges(m.snap)
	}
	restore := a.hold()
	a.tasks, a.rows, a.src, a.nextRun = m.snap.Tasks, m.snap.Rows, m.snap.Src, m.snap.Next
	a.loaded = a.loaded || m.err == nil
	a.snapGen++
	a.snap = m.snap
	restore()
	if len(a.snap.Bad) == 0 {
		a.badHidden = false
	}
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

// sessKey names a session row across reloads. A continue reuses the session id, so the run is part of it.
func sessKey(s Sess) string { return fmt.Sprintf("%d|%s|%s", s.Run, s.Repo, s.Session) }

func sessIndex(t Task, key string) int {
	return slices.IndexFunc(t.Sessions, func(s Sess) bool { return sessKey(s) == key })
}

func (a *App) taskIndex(id string) int {
	return slices.IndexFunc(a.tasks, func(t Task) bool { return t.ID == id })
}

// hold remembers the selection and the open pages by id, because a reload moves the positions: a new
// run goes first, a removed task shifts the rest. The function it returns finds them again in the new
// data, and closes a page whose task or session is gone.
func (a *App) hold() func() {
	old := a.tasks
	taskID := func(t int) string {
		if t < 0 || t >= len(old) {
			return ""
		}
		return old[t].ID
	}
	sessOf := func(t, s int) string {
		if t < 0 || t >= len(old) || s < 0 || s >= len(old[t].Sessions) {
			return ""
		}
		return sessKey(old[t].Sessions[s])
	}
	selT, selS := "", ""
	if vis := a.visibleTasks(); len(vis) > 0 {
		t := vis[clamp(a.taskCur, len(vis))]
		selT, selS = taskID(t), sessOf(t, a.sessCur)
	}
	homeSel := ""
	if rows := a.visibleRows(); len(rows) > 0 {
		r := rows[clamp(a.homeCur, len(rows))]
		homeSel = taskID(r.Task) + "|" + sessOf(r.Task, r.Sess)
	}
	boardSel := ""
	if t, ok := a.boardTask(); ok {
		boardSel = taskID(t)
	}
	goalSel := ""
	if rows := a.goalRows(); len(rows) > 0 {
		goalSel = taskID(rows[clamp(a.goalCur, len(rows))])
	}
	notesT := ""
	if a.nt != nil {
		notesT = taskID(a.nt.task)
	}
	watchT, watchS, promptT := taskID(a.watchT), sessOf(a.watchT, a.watchS), taskID(a.promptT)
	var tweakT string
	var tweakS []string
	if a.tw != nil {
		tweakT = taskID(a.tw.t)
		for _, r := range a.tw.rows {
			tweakS = append(tweakS, sessOf(a.tw.t, r.s))
		}
	}
	return func() {
		for n, i := range a.visibleTasks() {
			if a.tasks[i].ID == selT {
				a.taskCur = n
				if s := sessIndex(a.tasks[i], selS); s >= 0 {
					a.sessCur = s
				}
			}
		}
		for n, r := range a.visibleRows() { // Home re-sorts on every reload: keep the same task and session
			key := a.tasks[r.Task].ID + "|"
			if r.Sess >= 0 && r.Sess < len(a.tasks[r.Task].Sessions) {
				key += sessKey(a.tasks[r.Task].Sessions[r.Sess])
			}
			if key == homeSel {
				a.homeCur = n
				break
			}
		}
		for c, ids := range a.boardCols() { // the card follows its task, also into another column
			for n, i := range ids {
				if a.tasks[i].ID == boardSel {
					a.boardCol, a.boardRow = c, n
				}
			}
		}
		for n, i := range a.goalRows() {
			if a.src[i].ID == goalSel {
				a.goalCur = n
			}
		}
		gone := false
		switch {
		case a.mode == mNotes && a.nt != nil:
			a.nt.task = a.taskIndex(notesT)
			gone = a.nt.task < 0 || a.nt.task >= len(a.src)
		case a.mode == mWatch:
			if a.watchT = a.taskIndex(watchT); a.watchT >= 0 {
				a.watchS = sessIndex(a.tasks[a.watchT], watchS)
			}
			gone = a.watchT < 0 || a.watchS < 0
		case a.mode == mPrompts:
			a.promptT = a.taskIndex(promptT)
			gone = a.promptT < 0
		case a.tw != nil:
			if a.tw.t = a.taskIndex(tweakT); a.tw.t >= 0 {
				for i := range a.tw.rows {
					a.tw.rows[i].s = sessIndex(a.tasks[a.tw.t], tweakS[i])
					gone = gone || a.tw.rows[i].s < 0
				}
			}
			gone = gone || a.tw.t < 0
		}
		if gone {
			a.mode, a.tw, a.nt, a.sessFoc, a.watchT, a.watchS, a.promptT = mMain, nil, nil, false, 0, 0, 0
			a.fail = "The task of that page is gone, so the page was closed."
		}
	}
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
				run := task.Run{Run: x.Run, Dir: x.Dir, At: x.Started.Format(time.RFC3339)}
				notify.Send("orch · "+t.ID, goal.Body(s.Src[i], run, word))
			}
		}
	}
}

// logOf is the text to show for a session.
func (a *App) logOf(s Sess) []string {
	switch {
	case a.live == nil:
		return s.Log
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
	if a.live == nil || (a.tab != tabHome && !a.onTasks()) {
		return ""
	}
	t, s, ok := a.current()
	if a.mode == mWatch {
		t, s, ok = a.watchT, a.watchS, true
	}
	if !ok || t >= len(a.tasks) || s >= len(a.tasks[t].Sessions) {
		return ""
	}
	return a.tasks[t].Sessions[s].ID
}

func (a *App) fetchLog() tea.Cmd {
	id := a.wantLog()
	if id == "" || a.logBusy { // one read at a time; logMsg asks again when the selection moved
		return nil
	}
	a.logBusy = true
	l := a.live
	return func() tea.Msg {
		out, _ := l.R.Claude.Logs(id)
		lines := strings.Split(strings.TrimRight(out, "\n \t"), "\n")
		return logMsg{id, lines[max(len(lines)-300, 0):]}
	}
}

type usageMsg struct {
	use     map[string]transcript.Usage
	missing []string // sessions with no file
}

// fetchUsage reads the session files of the task on screen. Sessions that are done are read once; sessions
// that still work are read again when refresh is set.
func (a *App) fetchUsage(refresh bool) tea.Cmd {
	if a.live == nil || a.usageBusy || (a.tab != tabHome && !a.onTasks()) || len(a.tasks) == 0 {
		return nil
	}
	t, _, _ := a.current()
	if a.tw != nil {
		t = a.tw.t // the tweak box shows the context use of its task's sessions
	}
	if t >= len(a.tasks) {
		return nil
	}
	var want []string
	for _, s := range a.tasks[t].Sessions {
		_, have := a.usage[s.Session]
		have = have || a.nofile[s.Session]
		if s.Session != "" && (!have || refresh && (s.State == ui.Working || s.State == ui.Needs)) {
			want = append(want, s.Session)
		}
	}
	if len(want) == 0 {
		return nil
	}
	a.usageBusy = true
	reader := a.live.Usage
	return func() tea.Msg {
		msg := usageMsg{use: map[string]transcript.Usage{}}
		for _, id := range want {
			if u, err := reader.Get(id); err == nil {
				msg.use[id] = u
			} else {
				msg.missing = append(msg.missing, id)
			}
		}
		return msg
	}
}

// act runs fn in the background and shows its result as a toast.
func (a *App) act(start string, fn func() (string, error)) tea.Cmd {
	run := func() tea.Msg {
		msg, err := fn()
		return actionMsg{toast: msg, err: err}
	}
	if start == "" {
		return run
	}
	return tea.Batch(a.setToast(start), run)
}

func (a *App) attach(t, s int) tea.Cmd {
	sess := a.tasks[t].Sessions[s]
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
	ac := &attachCmd{cmd: cmd}
	return tea.Exec(ac, func(err error) tea.Msg { return attachDoneMsg{err, ac.detached, sess.ID != ""} })
}

// attachDoneMsg comes back when you leave a session you attached to.
type attachDoneMsg struct {
	err        error
	detached   bool // you pressed a detach key
	background bool // a background session: it keeps running after a detach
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
	case is("fork") && (a.onTasks() || a.onBoard()) && ok && isTask && a.tasks[t].Sessions[s].Session != "":
		tk, base := a.src[t], a.tasks[t].Sessions[s].Session
		return a.act("Forking…", func() (string, error) {
			run, err := R.RunFrom(tk, "manual", base)
			return fmt.Sprintf("Started %s run %d as a fork", tk.ID, run.Run), err
		}), true
	case is("attach") && ok:
		return a.attach(t, s), true
	case is("done") && (a.onTasks() || a.onBoard()) && isTask:
		id, status := a.src[t].ID, nextDone(a.src[t].Status, a.tasks[t].Count > 0)
		return a.act("", func() (string, error) { return statusToast(id, status), R.SetStatus(id, status) }), true
	case is("todo") && (a.onTasks() || a.onBoard()) && isTask:
		tk := a.src[t]
		if tk.Status == "todo" || tk.Status == "" {
			return a.setToast(tk.ID + " is in To do already."), true
		}
		return a.act("", func() (string, error) { return statusToast(tk.ID, "todo"), R.SetStatus(tk.ID, "todo") }), true
	case is("edit") && (a.onTasks() || a.onBoard()) && isTask:
		return a.openTaskForm(a.src[t], true), true
	}
	return nil, false
}

// recordReports saves the summary and heads-up of each finished run (see package report).
func recordReports(l *Live, tasks []task.Task, agents []claudecli.Session) {
	done := map[string]bool{}
	for _, s := range agents {
		if sessionState(s) == ui.Ready {
			done[s.SessionID] = true
		}
	}
	reply := func(id string) string { use, _ := l.Usage.Get(id); return use.Result }
	for _, t := range tasks {
		runs, _ := l.R.Store.ReadRuns(t.ID)
		newest := map[string]int{} // a continued session counts under its newest run
		for i, r := range runs {
			newest[r.SessionID] = i
		}
		for i, r := range runs {
			if done[r.SessionID] && newest[r.SessionID] == i {
				report.Record(l.R.Cfg.TasksDir, t, r, reply)
			}
		}
	}
}
