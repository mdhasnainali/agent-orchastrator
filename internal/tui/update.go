package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"orch/internal/tui/keys"
	"orch/internal/tui/ui"
)

var scopeNames = []string{"All", "Scheduled", "Active", "Done"}

func (a *App) visibleTasks() []int {
	var out []int
	for i, t := range a.tasks {
		active := false
		for _, s := range t.Sessions {
			active = active || s.State == ui.Working || s.State == ui.Needs
		}
		ok := a.scope == 0 || (a.scope == 1 && t.Scheduled) || (a.scope == 2 && active) || (a.scope == 3 && t.Done)
		if ok && strings.Contains(strings.ToLower(t.ID+" "+t.Title+" "+t.Prompt), strings.ToLower(a.filter)) {
			out = append(out, i)
		}
	}
	return out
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

func clamp(v, n int) int { return max(0, min(v, n-1)) }

// current is the task and session under the cursor.
func (a *App) current() (t, s int, ok bool) {
	if a.tab == 0 {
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
	case a.tab == 0:
		a.homeCur = clamp(a.homeCur+d, len(a.visibleRows()))
	case a.sessFoc:
		if t, _, ok := a.current(); ok {
			a.sessCur = clamp(a.sessCur+d, len(a.tasks[t].Sessions))
		}
	default:
		a.taskCur = clamp(a.taskCur+d, len(a.visibleTasks()))
		a.sessCur = 0
	}
}

func (a *App) goTab(i int) {
	a.tab, a.mode, a.sessFoc, a.filter = (i+len(tabNames))%len(tabNames), mMain, false, ""
}

func (a *App) key(m tea.KeyPressMsg) tea.Cmd {
	switch a.overlay {
	case oHelp:
		if a.is(m, "back") || a.is(m, "help") || a.is(m, "quit") {
			a.overlay = oNone
		}
		return nil
	case oPalette:
		return a.paletteKey(m)
	case oConfirm:
		return a.confirmKey(m)
	case oLink:
		return a.linkKey(m)
	}
	if a.filtering {
		switch s := m.String(); {
		case s == "esc":
			a.filtering, a.filter = false, ""
		case s == "enter":
			a.filtering = false
		case s == "backspace" && a.filter != "":
			a.filter = a.filter[:len(a.filter)-1]
		case typed(m) != "":
			a.filter += typed(m)
		}
		a.homeCur, a.taskCur = 0, 0
		return nil
	}
	switch a.mode {
	case mForm:
		return a.formKey(m)
	case mWatch:
		return a.watchKey(m)
	}
	return a.mainKey(m)
}

func (a *App) mainKey(m tea.KeyPressMsg) tea.Cmd {
	is := func(id string) bool { return a.is(m, id) }
	switch {
	case is("quit"):
		a.quit = true
	case is("help"):
		a.overlay = oHelp
	case is("palette"):
		a.overlay, a.query, a.palCur = oPalette, "", 0
	case is("tab1"), is("tab2"), is("tab3"), is("tab4"):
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
			a.mode, a.sessFoc = mMain, false
		case a.fail != "":
			a.fail = ""
		case a.filter != "":
			a.filter = ""
		case a.banner != 0:
			a.dismissed = a.dismissed || a.banner == 1
			a.banner = 0
		}
	}
	if a.tab == 3 {
		return a.learnKey(m)
	}
	if a.tab > 1 {
		return nil
	}
	if is("new") && a.live != nil {
		return a.openForm("task", "new")
	}
	if is("new") {
		a.mode, a.formStep, a.formCur = mForm, 0, 0
		return nil
	}
	if len(a.tasks) == 0 {
		return nil
	}
	return a.listKey(m)
}

func (a *App) listKey(m tea.KeyPressMsg) tea.Cmd {
	is := func(id string) bool { return a.is(m, id) }
	t, s, ok := a.current()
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
	case is("link") && a.live != nil && ok && a.tasks[t].Hand && len(a.src) > 0:
		a.overlay, a.linkCur = oLink, 0
	case a.tab == 1 && is("scope"):
		a.scope, a.taskCur = (a.scope+1)%len(scopeNames), 0
	case a.tab == 1 && is("focus") && a.w >= 100:
		a.sessFoc = !a.sessFoc
	case a.tab == 1 && is("right"):
		if a.w >= 100 {
			a.sessFoc = true
		} else {
			a.mode, a.sessFoc = mDetail, true
		}
	case a.tab == 1 && is("left"):
		if a.mode == mDetail {
			a.mode = mMain
		}
		a.sessFoc = false
	case a.tab == 1 && is("edit"):
		a.mode, a.formStep, a.formCur = mForm, 0, 0
	case a.tab == 1 && is("done") && ok:
		a.tasks[t].Done = !a.tasks[t].Done
		return a.setToast("Marked " + a.tasks[t].ID + map[bool]string{true: " done", false: " as not done"}[a.tasks[t].Done])
	case a.tab == 1 && is("fork") && ok:
		return a.setToast(fmt.Sprintf("Demo: would fork %s r%d", a.tasks[t].ID, a.tasks[t].Sessions[s].Run))
	case is("run") && len(a.tasks) > 0:
		return a.setToast(fmt.Sprintf("Started %s · %s · %s", a.tasks[t].ID, a.tasks[t].Model, a.tasks[t].Effort))
	case is("enter") && ok:
		return a.setToast(fmt.Sprintf("Demo: would attach to %s r%d", a.tasks[t].ID, a.tasks[t].Sessions[s].Run))
	case is("watch") && ok:
		a.mode, a.watchT, a.watchS, a.follow, a.scroll = mWatch, t, s, true, 0
	case is("stop") && ok:
		if sess := a.tasks[t].Sessions[s]; (sess.State == ui.Working || sess.State == ui.Needs) && (a.live == nil || sess.ID != "") {
			a.overlay, a.yes = oConfirm, false
		}
	}
	return nil
}

func (a *App) watchKey(m tea.KeyPressMsg) tea.Cmd {
	switch {
	case a.is(m, "back"):
		a.mode = mMain
	case a.is(m, "follow"):
		a.follow = !a.follow
	case a.is(m, "up"):
		a.follow, a.scroll = false, max(a.scroll-1, 0)
	case a.is(m, "down"):
		a.scroll++
	case a.is(m, "enter"):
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

func (a *App) confirmKey(m tea.KeyPressMsg) tea.Cmd {
	switch s := m.String(); s {
	case "left", "right", "tab", "h", "l":
		a.yes = !a.yes
	case "esc", "n":
		a.overlay = oNone
	case "enter", "y":
		a.overlay = oNone
		if (a.yes || s == "y") && a.live != nil {
			return a.stop()
		}
		if a.yes || s == "y" {
			t, _, _ := a.current()
			return a.setToast("Stopped " + a.tasks[t].ID)
		}
	}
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
		if len(list) > 0 {
			return a.setToast("Demo: would run “" + list[clamp(a.palCur, len(list))].Name + "”")
		}
	case s == "backspace" && a.query != "":
		a.query, a.palCur = a.query[:len(a.query)-1], 0
	case typed(m) != "":
		a.query, a.palCur = a.query+typed(m), 0
	}
	return nil
}

func (a *App) paletteList() []keys.Action {
	var out []keys.Action
	for _, x := range keys.All {
		if strings.Contains(strings.ToLower(x.Name), strings.ToLower(a.query)) {
			out = append(out, x)
		}
	}
	return out
}

func (a *App) formKey(m tea.KeyPressMsg) tea.Cmd {
	n := len(formFields[a.formStep])
	cur := &a.formVals[a.formStep]
	if len(*cur) < n {
		*cur = make([]int, n)
	}
	switch s := m.String(); s {
	case "esc":
		if a.formStep == 0 {
			a.mode = mMain
		} else {
			a.formStep--
		}
		a.formCur = 0
	case "enter":
		if a.formStep < 2 {
			a.formStep++
			a.formCur = 0
		} else {
			a.mode = mMain
			return a.setToast("Demo: task saved")
		}
	case "tab", "down", "j":
		a.formCur = (a.formCur + 1) % n
	case "shift+tab", "up", "k":
		a.formCur = (a.formCur + n - 1) % n
	case "left", "h", "right", "l":
		d := 1
		if s == "left" || s == "h" {
			d = -1
		}
		f := formFields[a.formStep][a.formCur]
		if len(f.opts) > 0 {
			(*cur)[a.formCur] = ((*cur)[a.formCur] + d + len(f.opts)) % len(f.opts)
		}
	}
	return nil
}
