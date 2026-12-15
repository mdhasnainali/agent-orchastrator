package tui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"orch/internal/form"
	"orch/internal/tui/ui"
)

// window returns h lines of lines, scrolled so that line sel is visible.
func window(lines []string, sel, h int) []string {
	if len(lines) <= h {
		return lines
	}
	off := max(0, min(sel-h/2, len(lines)-h))
	return lines[off : off+h]
}

func plainFit(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

func (a *App) rowState(r Row) ui.State {
	if r.Sess < 0 {
		return ui.Scheduled
	}
	return a.tasks[r.Task].Sessions[r.Sess].State
}

func (a *App) homeLines(iw int, focused bool) (lines []string, sel int) {
	rows := a.visibleRows()
	cur := clamp(a.homeCur, len(rows))
	showWhen := iw >= 52
	for _, sec := range sectionOrder {
		var idx []int
		for i, r := range rows {
			if r.Section == sec {
				idx = append(idx, i)
			}
		}
		if len(idx) == 0 {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, a.p.Fg(a.sectionColor(sec)).Bold(true).Render(fmt.Sprintf("%s · %d", sec, len(idx))))
		for _, i := range idx {
			r := rows[i]
			t := a.tasks[r.Task]
			state := a.rowState(r)
			age := ""
			if r.Sess >= 0 {
				age = t.Sessions[r.Sess].Age
			}
			when := ""
			if showWhen {
				when = r.When
			}
			if i == cur {
				sel = len(lines)
			}
			infoW, whenW, ageW := 11, 0, 4
			if showWhen {
				whenW = 10
			}
			tw := max(iw-3-infoW-whenW-ageW, 8)
			_, _, c := a.p.Badge(state)
			text := func(s bool) string {
				return a.p.Seg(t.ID+" ", a.p.T.Secondary, true, s) + a.p.Seg(plainFit(t.Title, tw-2-len(t.ID))+" ", a.p.T.Text, s, s) +
					a.p.Seg(plainFit(r.Info, infoW), c, false, s) +
					a.p.Seg(plainFit(when, whenW), a.p.T.TextMuted, false, s) +
					a.p.Seg(fmt.Sprintf("%*s", ageW, age), a.p.T.TextMuted, false, s)
			}
			lines = append(lines, a.p.Row(i == cur, focused, state, iw, text))
		}
	}
	return lines, sel
}

// withFilter shows the filter text on the last line of a list.
func (a *App) withFilter(lines []string, h int) []string {
	f := a.filterText()
	if f == "" {
		return lines
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	return append(lines[:h-1], f)
}

// filterText is the filter as typed, with a cursor while you type; "" when there is no filter.
func (a *App) filterText() string {
	if !a.filtering && a.filter == "" {
		return ""
	}
	cursor := ""
	if a.filtering {
		cursor = "▏"
	}
	return a.p.Muted("/ ") + a.p.Plain(a.filter+cursor)
}

// preview is the right pane of Home: live output of the selected row.
func (a *App) preview(iw, h int) (string, []string) {
	rows := a.visibleRows()
	if len(rows) == 0 {
		return "Live output", []string{a.p.Muted("Nothing matches the filter.")}
	}
	r := rows[clamp(a.homeCur, len(rows))]
	t := a.tasks[r.Task]
	if r.Sess < 0 {
		lines := []string{a.p.Fg(a.p.T.Info).Bold(true).Render("◆ Scheduled") + a.p.Muted(" · next run "+t.Next),
			a.p.Muted(form.ModelLabel(t.Model) + " · " + t.Effort + " · " + t.Project), a.p.Muted(strings.Repeat("─", iw))}
		for _, l := range strings.Split(ansi.Wrap(t.Prompt, iw, ""), "\n") {
			lines = append(lines, a.p.Plain(l))
		}
		return t.ID + " · next run", lines
	}
	s := t.Sessions[r.Sess]
	if _, ok := a.useOf(s); ok && s.State != ui.Working && s.State != ui.Needs {
		return fmt.Sprintf("%s · run %d · result", t.ID, s.Run), a.sessionHead(t, s, iw, h, true)
	}
	return "Watching " + t.ID + " · live output", a.sessionHead(t, s, iw, h, true)
}

// sessionHead is the status line, the settings line, a rule and the tail of the log.
func (a *App) sessionHead(t Task, s Sess, iw, h int, withLog bool) []string {
	sym, word, c := a.p.Badge(s.State)
	if s.State == ui.Working {
		sym = ui.Spinner(a.frame, a.still)
	}
	head := a.p.Fg(c).Bold(true).Render(sym + " " + word)
	if s.Why != "" {
		head += a.p.Muted(" · " + s.Why)
	}
	lines := []string{head, a.p.Muted(form.ModelLabel(t.Model) + " · " + t.Effort + " · " + t.Project), a.p.Muted(strings.Repeat("─", iw))}
	if !withLog {
		return lines
	}
	if u, ok := a.useOf(s); ok && s.State != ui.Working && s.State != ui.Needs {
		// A finished session: its numbers and its last reply, not the raw screen text of `claude logs`.
		body := a.useLines(u, u.Duration(), iw)
		if room := h - len(lines) - len(body) - 3; room >= 3 {
			body = append(append(body, ""), a.resultLines(u, iw, room)...)
		}
		return append(lines, body[:min(len(body), max(h-len(lines)-2, 1))]...)
	}
	var log []string
	for _, l := range a.logOf(s) {
		log = append(log, strings.Split(ansi.Wrap(l, iw, ""), "\n")...)
	}
	room := h - len(lines) - 2
	if len(log) > room && room > 0 {
		log = log[len(log)-room:]
	}
	for _, l := range log {
		lines = append(lines, a.logLine(l))
	}
	if s.State == ui.Needs {
		lines = append(lines, "", a.p.Fg(a.p.T.Warn).Render("a attach and answer · ctrl+] comes back"))
	}
	return lines
}

func (a *App) emptyView(h int, title string) string {
	mid := h/2 - 3
	lines := make([]string, max(mid, 0))
	center := func(s string) string { return strings.Repeat(" ", max((a.w-4-ansi.StringWidth(s))/2, 0)) + s }
	lines = append(lines, center(a.p.Strong("No tasks yet.")), "",
		center(a.p.Plain("Press  n  to write your first task.")),
		center(a.p.Muted("A task is a prompt that Claude can run now or on a schedule.")))
	return a.p.Panel(title, lines, a.w, h, true)
}

func (a *App) sectionColor(sec string) color.Color {
	switch sec {
	case "NEEDS YOU":
		return a.p.T.Warn
	case "RUNNING":
		return a.p.T.Working
	case "UPCOMING":
		return a.p.T.Info
	case "RECENT":
		return a.p.T.OK
	}
	return a.p.T.Secondary
}

// logLine colors a line of session output by what it says.
func (a *App) logLine(l string) string {
	low := strings.ToLower(l)
	switch {
	case strings.Contains(low, "fail"), strings.Contains(low, "error"), strings.Contains(low, "traceback"):
		return a.p.Fg(a.p.T.Danger).Render(l)
	case strings.Contains(low, "allow?"), strings.Contains(low, "wants to"), strings.Contains(low, "waiting"):
		return a.p.Fg(a.p.T.Warn).Render(l)
	case strings.Contains(low, "passed"), strings.Contains(low, "... ok"), strings.Contains(low, "done"), strings.Contains(low, "success"):
		return a.p.Fg(a.p.T.OK).Render(l)
	case strings.HasPrefix(strings.TrimSpace(l), "$"), strings.HasPrefix(l, "  "):
		return a.p.Fg(a.p.T.Info).Render(l)
	}
	return a.p.Plain(l)
}
