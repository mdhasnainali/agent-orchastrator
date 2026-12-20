package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"orch/internal/config"
	"orch/internal/task"
	"orch/internal/tui/keys"
	"orch/internal/tui/ui"
)

var scopeNames = []string{"All", "Scheduled", "Active", "Done"}

// onTasks is true on the Tasks tab, and inside a project, which lists its tasks the same way.
func (a *App) onTasks() bool { return a.tab == tabTasks || (a.tab == tabProjects && a.projOpen != "") }

func (a *App) visibleTasks() []int {
	var out []int
	onDay := a.dayTaskIDs()
	for i, t := range a.tasks {
		active := false
		for _, s := range t.Sessions {
			active = active || s.State == ui.Working || s.State == ui.Needs
		}
		ok := a.scope == 0 || (a.scope == 1 && t.Scheduled) || (a.scope == 2 && active) || (a.scope == 3 && t.Done)
		if ok && (a.projOpen == "" || t.Project == a.projOpen) && (onDay == nil || onDay[t.ID]) && strings.Contains(strings.ToLower(t.ID+" "+t.Title+" "+t.Prompt), strings.ToLower(a.filter)) {
			out = append(out, i)
		}
	}
	return out
}

// dayTaskIDs is the set of task ids with a planned or finished run on a.taskDay; nil when no day is set.
func (a *App) dayTaskIDs() map[string]bool {
	if a.taskDay.IsZero() {
		return nil
	}
	ids := map[string]bool{}
	if d := a.calDays(a.taskDay, 1)[dayKey(a.taskDay)]; d != nil {
		for _, e := range d.list {
			if e.Task != "" {
				ids[e.Task] = true
			}
		}
	}
	return ids
}

func (a *App) visibleRows() []Row {
	var out []Row
	for _, r := range a.rows {
		if strings.Contains(strings.ToLower(a.tasks[r.Task].ID+" "+a.tasks[r.Task].Title), strings.ToLower(a.filter)) {
			out = append(out, r)
		}
	}
	return out
}

// nextDone is the status after d: done, or out of Done again, to Review when it ran and to To do when it never did.
func nextDone(status string, ran bool) string {
	switch {
	case status != "done":
		return "done"
	case ran:
		return "review"
	}
	return "todo"
}

func statusToast(id, status string) string {
	return map[string]string{"done": "Marked " + id + " done", "review": "Moved " + id + " back to Review", "todo": "Moved " + id + " back to To do"}[status]
}

func clamp(v, n int) int { return max(0, min(v, n-1)) }

// current is the task and session under the cursor.
func (a *App) current() (t, s int, ok bool) {
	if a.onBoard() {
		t, ok := a.boardTask()
		return t, 0, ok && len(a.tasks[t].Sessions) > 0
	}
	if a.tab == tabHome {
		rows := a.visibleRows()
		if len(rows) == 0 {
			return 0, 0, false
		}
		r := rows[clamp(a.homeCur, len(rows))]
		return r.Task, r.Sess, r.Sess >= 0
	}
	vis := a.visibleTasks()
	if len(vis) == 0 {
		return 0, 0, false
	}
	t = vis[clamp(a.taskCur, len(vis))]
	if len(a.tasks[t].Sessions) == 0 {
		return t, 0, false
	}
	return t, clamp(a.sessCur, len(a.tasks[t].Sessions)), true
}

func (a *App) move(d int) {
	switch {
	case a.tab == tabHome:
		a.homeCur = clamp(a.homeCur+d, len(a.visibleRows()))
	case a.sessFoc && (a.mode == mDetail || a.w >= 100): // the one-pane list has no session pane
		if t, _, ok := a.current(); ok {
			a.sessCur = clamp(a.sessCur+d, len(a.tasks[t].Sessions))
		}
	default:
		a.taskCur = clamp(a.taskCur+d, len(a.visibleTasks()))
		a.sessCur = 0
	}
}

// openTaskPage shows task t on the Tasks tab as a full page, with session s selected.
func (a *App) openTaskPage(t, s int) {
	from := a.tab
	a.goTab(tabTasks)
	if from == tabHome || from == tabGoals {
		a.backTo = from + 1
	}
	a.scope = 0 // All, so the task is in the list
	for n, i := range a.visibleTasks() {
		if i == t {
			a.taskCur = n
		}
	}
	a.sessCur, a.mode, a.sessFoc = s, mDetail, true
}

func (a *App) goTab(i int) {
	a.tab, a.mode, a.sessFoc, a.filter, a.taskDay, a.projOpen = (i+len(tabNames))%len(tabNames), mMain, false, "", time.Time{}, ""
	a.backTo = 0
}

// leaveDetail closes the task page. A page opened from Home or Goals goes back there.
func (a *App) leaveDetail() {
	if a.backTo > 0 {
		a.goTab(a.backTo - 1)
		return
	}
	a.mode, a.sessFoc = mMain, false
}

// noTask is true when the list on screen is empty, so no key may act on a task.
func (a *App) noTask() bool {
	if a.tab == tabHome {
		return len(a.visibleRows()) == 0
	}
	return len(a.visibleTasks()) == 0
}

// dropLast removes the last character of s.
func dropLast(s string) string {
	r := []rune(s)
	return string(r[:max(len(r)-1, 0)])
}

// keyOf turns a key name from the keys table into a key press.
func keyOf(k string) tea.KeyPressMsg {
	named := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"left": tea.KeyLeft, "right": tea.KeyRight, "up": tea.KeyUp, "down": tea.KeyDown}
	switch code, ok := named[k]; {
	case ok:
		return tea.KeyPressMsg{Code: code}
	case k == "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case strings.HasPrefix(k, "ctrl+") && len(k) > 5:
		return tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func (a *App) key(m tea.KeyPressMsg) tea.Cmd {
	switch a.overlay {
	case oHelp:
		switch {
		case a.is(m, "up"):
			a.scroll = max(a.scroll-1, 0)
		case a.is(m, "down"):
			a.scroll++
		case a.is(m, "back"), a.is(m, "help"), a.is(m, "quit"):
			a.overlay = oNone
		}
		return nil
	case oPalette:
		return a.paletteKey(m)
	case oConfirm, oDeleteProject:
		return a.askKey(m)
	}
	if a.filtering {
		switch s := m.String(); {
		case s == "esc":
			a.filtering, a.filter = false, ""
		case s == "enter":
			a.filtering = false
		case s == "backspace" && a.filter != "":
			a.filter = dropLast(a.filter)
		case typed(m) != "":
			a.filter += typed(m)
		}
		a.homeCur, a.taskCur = 0, 0
		return nil
	}
	switch a.mode {
	case mProject:
		return a.projectEditKey(m)
	case mForm:
		return a.formKey(m)
	case mWatch:
		return a.watchKey(m)
	case mTweak:
		return a.tweakKey(m)
	case mPrompts:
		return a.promptsKey(m)
	case mNotes:
		return a.notesKey(m)
	}
	return a.mainKey(m)
}

func (a *App) mainKey(m tea.KeyPressMsg) tea.Cmd {
	is := func(id string) bool { return a.is(m, id) }
	switch {
	case is("quit"):
		a.quit = true
	case is("help"):
		a.overlay, a.scroll = oHelp, 0
	case is("palette"):
		a.overlay, a.query, a.palCur = oPalette, "", 0
	case is("tab1"), is("tab2"), is("tab3"), is("tab4"), is("tab5"):
		a.goTab(int(m.String()[0] - '1'))
	case is("prev"):
		a.goTab(a.tab - 1)
	case is("next"):
		a.goTab(a.tab + 1)
	case is("banner") && a.live == nil:
		a.banner = (a.banner + 1) % 3
	case is("back"):
		switch {
		case a.mode == mDetail:
			a.leaveDetail()
		case a.fail != "":
			a.fail = ""
		case a.filter != "":
			a.filter = ""
		case a.tab == tabProjects && a.projOpen != "":
			a.projOpen, a.taskCur, a.sessFoc = "", 0, false
		case !a.taskDay.IsZero():
			a.goTab(tabCalendar)
			return nil
		case a.banner != 0:
			a.dismissed = a.dismissed || a.banner == 1
			if a.banner == 2 {
				a.errHidden = a.errText
			}
			a.banner = 0
		case len(a.snap.Bad) > 0:
			a.badHidden = true
		}
	}
	switch a.tab {
	case tabProjects:
		if a.projOpen == "" {
			return a.projectKey(m)
		}
		if is("project") {
			return a.openProjectEditor(a.projOpen)
		}
	case tabCalendar:
		return a.calKey(m)
	case tabGoals:
		return a.goalKey(m)
	}
	if is("new") {
		return a.openTaskForm(task.Task{Project: a.projOpen}, false)
	}
	if a.tab == tabHome && a.mode == mMain && is("view") {
		a.homeList = !a.homeList
		return nil
	}
	if len(a.tasks) == 0 {
		return nil
	}
	return a.listKey(m)
}

func (a *App) listKey(m tea.KeyPressMsg) tea.Cmd {
	is := func(id string) bool { return a.is(m, id) }
	if a.onBoard() {
		if cmd, handled := a.boardKey(m); handled {
			return cmd
		}
		if _, card := a.boardTask(); !card && !is("filter") {
			return nil // an empty column: no task to act on
		}
	}
	if !a.onBoard() && a.noTask() && !is("filter") && !is("scope") {
		return nil // an empty list: no task to act on
	}
	t, s, ok := a.current()
	switch {
	case is("tweak"):
		return a.openTweak(t, max(s, 0)) // a row with no session of its own stands for the newest run
	case is("prompts") && (a.onTasks() || a.onBoard() || len(a.visibleRows()) > 0):
		a.openPrompts(t)
		return nil
	case is("notes"):
		return a.openReports(t)
	}
	if is("enter") && a.onTasks() && a.mode != mDetail && !a.sessFoc && len(a.tasks) > 0 { // enter opens; a attaches
		a.mode, a.sessFoc = mDetail, true
		return nil
	}
	if is("enter") && a.tab == tabHome && len(a.visibleRows()) > 0 {
		a.openTaskPage(t, max(s, 0))
		return nil
	}
	if a.live != nil {
		if cmd, handled := a.liveKey(m, t, s, ok); handled {
			return cmd
		}
	}
	switch {
	case is("up"):
		a.move(-1)
	case is("down"):
		a.move(1)
	case is("filter"):
		a.filtering = true
	case a.onTasks() && is("scope"):
		a.scope, a.taskCur = (a.scope+1)%len(scopeNames), 0
	case a.onTasks() && is("focus") && a.w >= 100 && a.mode != mDetail:
		a.sessFoc = !a.sessFoc
	case a.onTasks() && is("right"):
		if a.w >= 100 {
			a.sessFoc = true
		} else {
			a.mode, a.sessFoc = mDetail, true
		}
	case a.onTasks() && is("left"):
		if a.mode == mDetail {
			a.leaveDetail()
			return nil
		}
		a.sessFoc = false
	case a.onTasks() && is("edit") && len(a.tasks) > 0:
		return a.openTaskForm(demoToTask(a.tasks[t]), true)
	case (a.onTasks() || a.onBoard()) && is("done"):
		tk := &a.tasks[t]
		tk.Status = nextDone(tk.Status, tk.Count > 0)
		tk.Done = tk.Status == "done"
		return a.setToast(statusToast(tk.ID, tk.Status))
	case (a.onTasks() || a.onBoard()) && is("todo"):
		tk := &a.tasks[t]
		tk.Status, tk.Done = "todo", false
		return a.setToast(statusToast(tk.ID, tk.Status))
	case (a.onTasks() || a.onBoard()) && is("fork") && ok:
		return a.setToast(fmt.Sprintf("Demo: would fork %s r%d", a.tasks[t].ID, a.tasks[t].Sessions[s].Run))
	case is("run") && len(a.tasks) > 0:
		return a.setToast(fmt.Sprintf("Started %s · %s · %s", a.tasks[t].ID, a.tasks[t].Model, a.tasks[t].Effort))
	case is("attach") && ok:
		return a.setToast(fmt.Sprintf("Demo: would attach to %s r%d", a.tasks[t].ID, a.tasks[t].Sessions[s].Run))
	case (a.onTasks() || a.onBoard()) && is("delete"):
		return a.askDelete(t)
	case is("watch") && ok:
		a.watchFrom, a.mode, a.watchT, a.watchS, a.follow, a.scroll = a.mode, mWatch, t, s, true, 0
	case is("stop") && ok:
		return a.askStop(t, s)
	}
	return nil
}

func (a *App) watchKey(m tea.KeyPressMsg) tea.Cmd {
	switch {
	case a.is(m, "back"):
		a.mode = a.watchFrom
	case a.is(m, "follow"):
		a.follow = !a.follow
	case a.is(m, "up"):
		a.follow, a.scroll = false, max(a.scroll-1, 0)
	case a.is(m, "down"):
		a.scroll++
	case a.is(m, "attach"):
		if a.live != nil {
			return a.attach(a.watchT, a.watchS)
		}
		s := a.tasks[a.watchT].Sessions[a.watchS]
		return a.setToast(fmt.Sprintf("Demo: would attach to %s r%d", a.tasks[a.watchT].ID, s.Run))
	case a.is(m, "quit"):
		a.quit = true
	}
	return nil
}

// askKey answers the open popup. Enter confirms only after you moved to Yes; y confirms at once.
func (a *App) askKey(m tea.KeyPressMsg) tea.Cmd {
	switch s := m.String(); s {
	case "left", "right", "tab", "h", "l":
		a.yes = !a.yes
	case "esc", "n", "enter", "y":
		q := a.ask
		a.overlay, a.ask = oNone, nil
		if s == "y" || s == "enter" && a.yes {
			return q.do()
		}
		if q.no != nil {
			q.no()
		}
	}
	return nil
}

// askStop asks before it stops session s of task t. The popup keeps the session it was asked for.
func (a *App) askStop(t, s int) tea.Cmd {
	tk, sess := a.tasks[t], a.tasks[t].Sessions[s]
	alive := isLive(sess) || a.live != nil && sess.State == ui.Ready
	if !alive || a.live != nil && sess.ID == "" {
		return a.setToast(fmt.Sprintf("Run %d of %s is not running. There is nothing to stop.", sess.Run, tk.ID))
	}
	a.overlay, a.yes = oConfirm, false
	a.ask = &confirm{"Stop session", []string{
		a.p.Strong(fmt.Sprintf("Stop %s · %s, run %d?", tk.ID, tk.Title, sess.Run)),
		a.p.Plain("The session stops. Its chat stays in Claude,"),
		a.p.Plain("and you can open it again later.")}, "Yes, stop it", func() tea.Cmd {
		if a.live == nil {
			return a.setToast("Stopped " + tk.ID)
		}
		R := a.live.R
		return a.act("", func() (string, error) { return "Stopped " + tk.ID, R.Claude.Stop(sess.ID) })
	}, nil}
	return nil
}

// askDelete asks before it deletes task t for good.
func (a *App) askDelete(t int) tea.Cmd {
	tk := a.tasks[t]
	var src task.Task
	real := a.live != nil && t < len(a.src)
	if real {
		src = a.src[t]
	}
	lines := []string{a.p.Strong(fmt.Sprintf("Delete %s · %s for good?", tk.ID, tk.Title)),
		a.p.Plain("Its file, runs and reports are removed."),
		a.p.Plain("Its sessions are stopped and leave Claude's list."),
		a.p.Plain("The chats stay in Claude. You cannot undo this.")}
	if src.Kind == "goal" {
		if p, ok := a.planOf(src); ok {
			lines = append(lines, a.p.Plain("Its plan task "+p.ID+" is deleted too."))
		}
		lines = append(lines, a.p.Plain("The folder and your notes stay:"), a.p.Muted(config.Tilde(config.ExpandHome(src.Dir))))
	}
	if n := liveCount(tk); n > 0 {
		lines = append(lines, a.p.Fg(a.p.T.Warn).Render(fmt.Sprintf("%d session(s) of it still run. They are stopped.", n)))
	}
	a.overlay, a.yes = oConfirm, false
	a.ask = &confirm{"Delete task", lines, "Yes, delete it", func() tea.Cmd {
		if a.mode == mDetail {
			a.leaveDetail()
		}
		if !real {
			return a.setToast("Demo: nothing is deleted.")
		}
		R := a.live.R
		return a.act("", func() (string, error) {
			kept, err := R.Delete(src)
			if kept > 0 {
				return fmt.Sprintf("Deleted %s. Claude kept %d session(s): their worktree has unpushed work.", src.ID, kept), err
			}
			return "Deleted " + src.ID, err
		})
	}, nil}
	return nil
}

func (a *App) paletteKey(m tea.KeyPressMsg) tea.Cmd {
	list := a.paletteList()
	switch s := m.String(); {
	case s == "esc":
		a.overlay = oNone
	case s == "up":
		a.palCur = clamp(a.palCur-1, len(list))
	case s == "down":
		a.palCur = clamp(a.palCur+1, len(list))
	case s == "enter":
		a.overlay = oNone
		// shortcut: the action runs as its key press, so a key with two meanings (f, t) does what it
		// means on this screen; give actions their own functions if that confuses.
		if len(list) > 0 {
			return a.key(keyOf(list[clamp(a.palCur, len(list))].Binding.Keys()[0]))
		}
	case s == "backspace" && a.query != "":
		a.query, a.palCur = dropLast(a.query), 0
	case typed(m) != "":
		a.query, a.palCur = a.query+typed(m), 0
	}
	return nil
}

// actions is the key table. The real app leaves out the keys that only the demo has.
func (a *App) actions() []keys.Action {
	if a.live == nil {
		return keys.All
	}
	return slices.DeleteFunc(slices.Clone(keys.All), func(x keys.Action) bool { return x.ID == "banner" })
}

func (a *App) paletteList() []keys.Action {
	var out []keys.Action
	for _, x := range a.actions() {
		if strings.Contains(strings.ToLower(x.Name), strings.ToLower(a.query)) {
			out = append(out, x)
		}
	}
	return out
}
