package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"orch/internal/form"
	"orch/internal/tui/ui"
)

// liveCount is how many sessions of the task are working or waiting for you.
func liveCount(t Task) (n int) {
	for _, s := range t.Sessions {
		if s.State == ui.Working || s.State == ui.Needs {
			n++
		}
	}
	return n
}

// taskState is the symbol of a task row: its live session, else its own kind.
func taskState(t Task) ui.State {
	best := ui.Todo
	for _, s := range t.Sessions {
		if s.State == ui.Needs {
			return ui.Needs
		}
		if s.State == ui.Working {
			best = ui.Working
		}
	}
	switch {
	case best == ui.Working:
		return ui.Working
	case t.Done:
		return ui.Done
	case len(t.Sessions) > 0 && t.Sessions[0].State == ui.Failed: // a failed last run must show in the list
		return ui.Failed
	case t.Status == "review" && !t.Repeat:
		return ui.Review
	case t.Scheduled:
		return ui.Scheduled
	}
	return ui.Todo
}

func (a *App) taskLines(iw int, focused bool) (lines []string, sel int) {
	vis := a.visibleTasks()
	cur := clamp(a.taskCur, len(vis))
	for n, i := range vis {
		t := a.tasks[i]
		state := taskState(t)
		extra := ""
		if iw >= 50 {
			extra = t.Project
		}
		liveW := 0 // the narrow list leaves "1 live" out: the symbol says it, and the title needs the room
		if iw >= 50 {
			liveW = 8
		}
		tw := max(iw-3-liveW-4-len(extra)-2, 8)
		_, _, c := a.p.Badge(state)
		live := ""
		if n := liveCount(t); n > 0 && liveW > 0 {
			live = fmt.Sprintf("%d live", n)
		}
		text := func(s bool) string {
			return a.p.Seg(t.ID+" ", a.p.T.Secondary, true, s) + a.p.Seg(plainFit(t.Title, tw-2-len(t.ID))+" ", a.p.T.Text, s, s) +
				a.p.Seg(plainFit(extra, len(extra)+2), a.p.T.Info, false, s) +
				a.p.Seg(plainFit(live, liveW), c, true, s) +
				a.p.Seg(fmt.Sprintf("%4s", fmt.Sprintf("×%d", t.Count)), c, false, s)
		}
		if n == cur {
			sel = len(lines)
		}
		lines = append(lines, a.p.Row(n == cur, focused, state, iw, text))
	}
	return lines, sel
}

func (a *App) scopeLine(n, w int) string {
	var parts []string
	for i, s := range scopeNames {
		if i == a.scope {
			parts = append(parts, a.p.Strong(s))
		} else {
			parts = append(parts, a.p.Muted(s))
		}
	}
	line := strings.Join(parts, a.p.Muted(" · "))
	if suffix := fmt.Sprintf("  %d tasks", n); ansi.StringWidth(line)+len(suffix) <= w {
		line += a.p.Muted(suffix)
	}
	return line
}

func (a *App) tasksView(h int) string {
	if len(a.tasks) == 0 {
		return a.emptyView(h, "Tasks")
	}
	vis := a.visibleTasks()
	listPanel := func(w int, focused bool) string {
		lines, sel := a.taskLines(w-4, focused)
		title := fmt.Sprintf("Tasks · %d", len(vis))
		if a.projOpen != "" && len(vis) == 0 && a.filter == "" {
			lines = []string{a.p.Muted("No tasks in this project yet. Press n to create one.")}
		}
		if !a.taskDay.IsZero() {
			title = fmt.Sprintf("Tasks · %s · %d", a.taskDay.Format("Mon Jan 2"), len(vis))
			if len(vis) == 0 {
				lines = []string{a.p.Muted("No tasks on this day. Press esc for the calendar.")}
			}
		}
		lines = a.withFilter(window(lines, sel, h-3), h-2)
		for len(lines) < h-3 {
			lines = append(lines, "")
		}
		lines = append(lines[:min(len(lines), h-3)], a.scopeLine(len(vis), w-4))
		return a.p.Panel(title, lines, w, h, focused)
	}
	if a.mode == mDetail {
		return a.detailPanel(a.w, h, true)
	}
	if a.w < 100 {
		return listPanel(a.w, true)
	}
	return ui.Beside(listPanel(36, !a.sessFoc), a.detailPanel(a.w-37, h, a.sessFoc))
}

func (a *App) detailPanel(w, h int, focused bool) string {
	vis := a.visibleTasks()
	if len(vis) == 0 {
		msg := "Nothing matches the filter."
		if a.projOpen != "" && a.filter == "" {
			msg = "No task to show."
		}
		return a.p.Panel("Task", []string{a.p.Muted(msg)}, w, h, focused)
	}
	t := a.tasks[vis[clamp(a.taskCur, len(vis))]]
	iw := w - 4
	state := taskState(t)
	sym, word, c := a.p.Badge(state)
	head := a.p.Fg(c).Bold(true).Render(sym + " " + word)
	for _, s := range t.Sessions {
		if s.State == ui.Needs && s.Why != "" {
			head += a.p.Muted(" · " + s.Why + " · " + s.Age)
		}
	}
	sched, next := "none", "—"
	if t.Schedule != "" {
		sched = t.Schedule
	}
	if t.Next != "" {
		next = t.Next
	}
	project := t.Project
	if project == "" {
		project = "—"
	}
	wide := iw >= wideAt
	setW := iw // the settings take the whole width, or a column on the left of the usage
	if wide {
		setW = 34
	}
	value := func(l, v string) string { return a.p.Muted(fmt.Sprintf("%-12s", l)) + a.p.Plain(v) } // color marks state only
	pair := func(l1, v1, l2, v2 string) string {
		return ui.Fit(ui.Fit(value(l1, v1), setW/2-2)+"  "+value(l2, v2), setW)
	}
	settings := []string{a.heading("Settings", "", "", setW),
		pair("Project", project, "Model", form.ModelLabel(t.Model)),
		pair("Permission", t.Access, "Effort", t.Effort),
		pair("Schedule", sched, "Next run", next)}
	if wide { // one column: it sits beside the usage, which is as tall
		settings = []string{settings[0],
			value("Project", project), value("Model", form.ModelLabel(t.Model)), value("Effort", t.Effort),
			value("Permission", t.Access), value("Schedule", sched), value("Next run", next)}
	}
	if t.Skipped != "" {
		settings = append(settings, ui.Fit(a.p.Fg(a.p.T.Danger).Render(a.sym("✗", "x")+" A scheduled run did not start · "+t.Skipped), setW))
	}
	lines := []string{head, ""}
	usage := a.usageBlock(t, iw)
	if wide { // settings and usage side by side: the page is wide, so use the width and save lines
		lines = append(lines, besideLines(settings, a.usageBlock(t, iw-setW-4), setW, 4, iw-setW-4)...)
		usage = nil
	} else {
		lines = append(lines, settings...)
	}
	border := a.p.Fg(a.p.T.Border)
	all := versions(t)
	note, text := "", t.Prompt
	if len(all) > 1 { // the newest version; P shows every one
		note, text = fmt.Sprintf("v%d of %d · P shows all", len(all), len(all)), all[len(all)-1].Text
	}
	promptFull := []string{a.heading("Prompt", note, "", iw), border.Render("╭" + strings.Repeat("─", iw-2) + "╮")}
	for i, l := range strings.Split(ansi.Wrap(text, iw-4, ""), "\n") {
		if i >= 3 {
			break
		}
		promptFull = append(promptFull, border.Render("│ ")+ui.Fit(a.p.Plain(l), iw-4)+border.Render(" │"))
	}
	promptFull = append(promptFull, border.Render("╰"+strings.Repeat("─", iw-2)+"╯"))
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	short := "Prompt "
	if len(all) > 1 {
		short = fmt.Sprintf("Prompt v%d ", len(all))
	}
	promptShort := []string{ui.Fit(a.p.Fg(a.p.T.Secondary).Bold(true).Render(short)+a.p.Plain(first), iw)}

	// The sessions come first. When room is short the prompt shrinks, then the usage, then the prompt goes.
	room := h - 2
	sessions := min(len(t.Sessions), 3)
	block := func(b []string) int {
		if len(b) == 0 {
			return 0
		}
		return len(b) + 1 // and the blank line after it
	}
	fits := func(u, p []string, extra int) bool { return room >= len(lines)+1+block(u)+block(p)+2+sessions+extra }
	usageShort := []string{a.usageLine(t, iw)}
	if wide {
		usageShort = nil
	}
	prompt := promptFull
	switch {
	case fits(usage, promptFull, 9): // 9: the facts about the selected session come before a big prompt
	case fits(usage, promptShort, 0):
		prompt = promptShort
	case fits(usageShort, promptShort, 0):
		usage, prompt = usageShort, promptShort
	default:
		usage, prompt = usageShort, nil
	}
	fixed := len(lines) + 1 + block(usage) + block(prompt) + 2
	rowsShown := min(len(t.Sessions), max(3, room-fixed-6))
	rowsRoom := max(min(rowsShown, room-fixed), 1)
	lines = append(lines, "")
	for _, b := range [][]string{usage, prompt} {
		if len(b) > 0 {
			lines = append(append(lines, b...), "")
		}
	}

	hint := "⏎ open"
	if a.sessFoc || a.mode == mDetail {
		hint = "a attach · c tweak · x stop · w watch · f fork · r run"
	}
	title := a.heading(fmt.Sprintf("Sessions · %d", t.Count)+liveSuffix(t), "", a.p.Muted(hint), iw)
	cols := a.sessionColumns(iw)
	lines = append(lines, title, a.p.Muted("   "+ui.Fit(cols.header(), iw-3)))
	cur := clamp(a.sessCur, len(t.Sessions))
	var rows []string
	for i, s := range t.Sessions {
		s := s
		rows = append(rows, a.p.Row(i == cur, focused && a.sessFoc || a.mode == mDetail, s.State, iw, func(sel bool) string { return a.sessionRow(s, cols, sel) }))
	}
	lines = append(lines, window(rows, cur, rowsRoom)...)
	if len(t.Sessions) > 0 {
		detail := a.sessionDetail(t.Sessions[cur], version(t, t.Sessions[cur].Run), iw, room-len(lines))
		if len(detail) > 0 && len(detail) < room-len(lines) { // a blank line above it, only when nothing is cut for it
			lines = append(lines, "")
		}
		lines = append(lines, detail...)
	}
	return a.p.Panel(t.ID+" · "+t.Title, lines, w, h, focused)
}

// sessionCols says which columns of the session table fit.
type sessionCols struct{ model, tokens, ctx, dur bool }

func (a *App) sessionColumns(iw int) sessionCols {
	return sessionCols{model: iw >= 74, tokens: iw >= 62, ctx: iw >= 62, dur: iw >= 88}
}

func (c sessionCols) header() string {
	h := fmt.Sprintf("%-4s%-17s%-10s%-11s", "RUN", "WHEN", "TRIGGER", "STATE")
	if c.model {
		h += fmt.Sprintf("%-13s", "MODEL")
	}
	if c.tokens {
		h += fmt.Sprintf("%-8s", "TOKENS")
	}
	if c.ctx {
		h += fmt.Sprintf("%-6s", "CTX")
	}
	if c.dur {
		h += fmt.Sprintf("%-8s", "TIME")
	}
	return h + "ID"
}

// sessionRow is one line of the session table. A session with no file shows dashes in the usage columns.
func (a *App) sessionRow(s Sess, c sessionCols, sel bool) string {
	_, word, sc := a.p.Badge(s.State)
	row := a.p.Seg(fmt.Sprintf("r%-2d ", s.Run), a.p.T.Text, sel, sel) +
		a.p.Seg(plainFit(s.When, 17), a.p.T.Text, false, sel) +
		a.p.Seg(plainFit(s.Trigger, 10), a.p.T.Text, false, sel) +
		a.p.Seg(plainFit(word, 11), sc, false, sel)
	u, ok := a.useOf(s)
	dash := func(w int) string { return a.p.Seg(plainFit("—", w), a.p.T.TextMuted, false, sel) }
	if c.model {
		if ok && len(u.Models) > 0 {
			row += a.p.Seg(plainFit(form.ModelLabel(u.Models[len(u.Models)-1]), 13), a.p.T.Text, false, sel)
		} else {
			row += dash(13)
		}
	}
	if c.tokens {
		if ok {
			row += a.p.Seg(plainFit(tokens(u.Total()), 8), a.p.T.Text, false, sel)
		} else {
			row += dash(8)
		}
	}
	if c.ctx {
		if ok && u.Context > 0 {
			row += a.p.Seg(plainFit(fmt.Sprintf("%d%%", u.Percent()), 6), a.ctxColor(u.Percent()), true, sel)
		} else {
			row += dash(6)
		}
	}
	if c.dur {
		if ok {
			row += a.p.Seg(plainFit(span(u.Duration()), 8), a.p.T.Text, false, sel)
		} else {
			row += dash(8)
		}
	}
	return row + a.p.Seg(s.Short, a.p.T.TextMuted, false, sel)
}

func liveSuffix(t Task) string {
	if n := liveCount(t); n > 0 {
		return fmt.Sprintf(" · %d live", n)
	}
	return ""
}
