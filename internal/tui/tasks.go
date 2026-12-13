package tui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"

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
	case t.Scheduled:
		return ui.Scheduled
	case len(t.Sessions) > 0 && t.Sessions[0].State == ui.Failed:
		return ui.Failed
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
		tw := max(iw-3-12-len(extra)-2, 8)
		_, _, c := a.p.Badge(state)
		live := ""
		if n := liveCount(t); n > 0 {
			live = fmt.Sprintf("%d live", n)
		}
		text := func(s bool) string {
			return a.p.Seg(t.ID+" ", a.p.T.Secondary, true, s) + a.p.Seg(plainFit(t.Title, tw-2-len(t.ID))+" ", a.p.T.Text, s, s) +
				a.p.Seg(plainFit(extra, len(extra)+2), a.p.T.Info, false, s) +
				a.p.Seg(fmt.Sprintf("%-8s", live), c, true, s) +
				a.p.Seg(fmt.Sprintf("×%-3d", t.Count), c, false, s)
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
		lines = a.withFilter(window(lines, sel, h-3), h-2)
		for len(lines) < h-3 {
			lines = append(lines, "")
		}
		lines = append(lines[:min(len(lines), h-3)], a.scopeLine(len(vis), w-4))
		return a.p.Panel(fmt.Sprintf("Tasks · %d", len(vis)), lines, w, h, focused)
	}
	if a.mode == mDetail {
		return a.detailPanel(a.w, h, true)
	}
	if a.w < 100 {
		return listPanel(a.w, true)
	}
	return ui.Beside(listPanel(36, !a.sessFoc), a.detailPanel(a.w-36, h, a.sessFoc))
}

func (a *App) detailPanel(w, h int, focused bool) string {
	vis := a.visibleTasks()
	if len(vis) == 0 {
		return a.p.Panel("Task", []string{a.p.Muted("Nothing matches the filter.")}, w, h, focused)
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
	half := iw / 2
	pair := func(l1, v1 string, c1 color.Color, l2, v2 string, c2 color.Color) string {
		return ui.Fit(a.p.Muted(fmt.Sprintf("%-10s", l1))+a.p.Fg(c1).Render(v1), half) + a.p.Muted(fmt.Sprintf("%-10s", l2)) + a.p.Fg(c2).Render(v2)
	}
	sched, next := "none", "—"
	if t.Scheduled {
		sched, next = t.Schedule, t.Next
	}
	lines := []string{head, "",
		pair("PROJECT", t.Project, a.p.T.Info, "MODEL", t.Model, a.p.T.Secondary),
		pair("ACCESS", accessWords[t.Access], a.p.T.OK, "EFFORT", effortWords[t.Effort]+" ("+t.Effort+")", a.p.T.Working),
		pair("SCHEDULE", sched, a.p.T.Info, "NEXT RUN", next, a.p.T.Info),
		"", a.p.Fg(a.p.T.Secondary).Bold(true).Render("PROMPT"), a.p.Fg(a.p.T.Border).Render("╭" + strings.Repeat("─", iw-2) + "╮")}
	for i, l := range strings.Split(ansi.Wrap(t.Prompt, iw-4, ""), "\n") {
		if i >= 3 {
			break
		}
		lines = append(lines, a.p.Fg(a.p.T.Border).Render("│ ")+ui.Fit(a.p.Plain(l), iw-4)+a.p.Fg(a.p.T.Border).Render(" │"))
	}
	lines = append(lines, a.p.Fg(a.p.T.Border).Render("╰"+strings.Repeat("─", iw-2)+"╯"), "")
	hint := "⏎ attach · w watch · f fork"
	title := a.p.Fg(a.p.T.Secondary).Bold(true).Render(fmt.Sprintf("SESSIONS · %d", t.Count) + liveSuffix(t))
	if iw >= 60 {
		title = ui.Fit(title, iw-len(hint)+0) + a.p.Muted(hint)
	}
	lines = append(lines, title)
	cur := clamp(a.sessCur, len(t.Sessions))
	rowsRoom := max(h-2-len(lines), 1)
	var rows []string
	for i, s := range t.Sessions {
		s := s
		_, word, sc := a.p.Badge(s.State)
		text := func(sel bool) string {
			return a.p.Seg(fmt.Sprintf("r%-2d ", s.Run), a.p.T.Text, sel, sel) +
				a.p.Seg(plainFit(s.When, 17), a.p.T.Text, false, sel) +
				a.p.Seg(plainFit(s.Trigger, 10), a.p.T.Info, false, sel) +
				a.p.Seg(plainFit(word, 11), sc, false, sel) +
				a.p.Seg(s.Short, a.p.T.TextMuted, false, sel)
		}
		rows = append(rows, a.p.Row(i == cur, focused && a.sessFoc || a.mode == mDetail, s.State, iw, text))
	}
	lines = append(lines, window(rows, cur, rowsRoom)...)
	return a.p.Panel(t.ID+" · "+t.Title, lines, w, h, focused)
}

func liveSuffix(t Task) string {
	if n := liveCount(t); n > 0 {
		return fmt.Sprintf(" · %d live", n)
	}
	return ""
}
