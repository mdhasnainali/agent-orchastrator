package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"orch/internal/form"
	"orch/internal/transcript"
	"orch/internal/tui/ui"
)

// tokens writes a count short: 950, 118k, 1.4M.
func tokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%dk", n/1000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// span writes a time span short: 40s, 22m, 2h 41m, 1d 3h.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
}

// modelNames writes model ids as people say them: claude-sonnet-5-5 is Sonnet 5.5.
func modelNames(ids []string) string {
	var out []string
	for _, id := range ids {
		out = append(out, form.ModelLabel(id))
	}
	return strings.Join(out, ", ")
}

func (a *App) windowWord(w int) string {
	if w >= 1_000_000 {
		return "1M"
	}
	return fmt.Sprintf("%dk", w/1000)
}

// ctxColor is green while there is room, yellow when the window fills, red when it is nearly full.
func (a *App) ctxColor(pct int) color.Color {
	switch {
	case pct >= 90:
		return a.p.T.Danger
	case pct >= 70:
		return a.p.T.Warn
	}
	return a.p.T.OK
}

// ctxBar draws the context fill as a bar of w cells.
func (a *App) ctxBar(pct, w int) string {
	n := min(pct*w/100, w)
	full, empty := a.sym("█", "#"), a.sym("░", "-")
	return a.p.Fg(a.ctxColor(pct)).Render(strings.Repeat(full, n)) + a.p.Muted(strings.Repeat(empty, w-n))
}

// useOf is what a session used, if it is known: the demo has it in the data, a live session in the cache.
func (a *App) useOf(s Sess) (transcript.Usage, bool) {
	if s.Use != nil {
		return *s.Use, true
	}
	u, ok := a.usage[s.Session]
	return u, ok && s.Session != ""
}

// taskUse adds up the sessions of a task. known is how many sessions have a file; dur is their time added.
func (a *App) taskUse(t Task) (sum transcript.Usage, known int, dur time.Duration) {
	for _, s := range t.Sessions {
		if u, ok := a.useOf(s); ok && !s.Continued { // the same session file as a later run
			sum.Add(u)
			known++
			dur += u.Duration()
		}
	}
	return sum, known, dur
}

func (a *App) label(l string) string { return a.p.Muted(fmt.Sprintf("%-10s", l)) }

// wideAt is the inner width from which the task page puts two blocks side by side.
const wideAt = 84

// heading is a section title, a grey note and a grey rule to the end of the line. right, if given, ends the line.
func (a *App) heading(title, note, right string, iw int) string {
	h := a.p.Fg(a.p.T.Secondary).Bold(true).Render(title)
	if note != "" {
		h += a.p.Muted(" · " + note)
	}
	rest := iw - ansi.StringWidth(h) - 1
	if right != "" && rest-ansi.StringWidth(right)-1 >= 2 {
		return h + " " + a.p.Muted(strings.Repeat("─", rest-ansi.StringWidth(right)-1)) + " " + right
	}
	if rest < 2 {
		return ui.Fit(h, iw)
	}
	return h + " " + a.p.Muted(strings.Repeat("─", rest))
}

// besideLines puts block r to the right of block l: l in lw cells, then gap cells, then r cut to rw.
func besideLines(l, r []string, lw, gap, rw int) []string {
	out := make([]string, max(len(l), len(r)))
	for i := range out {
		var x, y string
		if i < len(l) {
			x = l[i]
		}
		if i < len(r) {
			y = r[i]
		}
		out[i] = ui.Fit(x, lw) + strings.Repeat(" ", gap) + ui.Fit(y, rw)
	}
	return out
}

// useLines are the facts of one session, or of a task with its sessions added up: model, activity, tokens, context.
func (a *App) useLines(u transcript.Usage, dur time.Duration, iw int) []string {
	pad := strings.Repeat(" ", 10)
	split := fmt.Sprintf("in %s · out %s · cache read %s · cache write %s", tokens(u.Input), tokens(u.Output), tokens(u.CacheRead), tokens(u.CacheWrite))
	if len(split) > iw-10 {
		split = fmt.Sprintf("in %s · out %s · cache %s", tokens(u.Input), tokens(u.Output), tokens(u.CacheRead+u.CacheWrite))
	}
	lines := []string{
		a.label("Model") + a.p.Plain(modelNames(u.Models)),
		a.label("Activity") + a.p.Plain(fmt.Sprintf("%d replies · %d tool calls · %s", u.Turns, u.ToolCalls, span(dur))),
		a.label("Tokens") + a.p.Fg(a.p.T.TextStrong).Bold(true).Render(tokens(u.Total())+" total"),
		pad + a.p.Muted(split),
	}
	if u.Context > 0 {
		pct := u.Percent()
		of := fmt.Sprintf("  %s of %s at the last reply", tokens(u.Context), a.windowWord(u.Window()))
		if 10+12+1+4+len(of) > iw { // the words go first when the line is short
			of = fmt.Sprintf("  %s of %s", tokens(u.Context), a.windowWord(u.Window()))
		}
		lines = append(lines, a.label("Context")+a.ctxBar(pct, 12)+" "+a.p.Fg(a.ctxColor(pct)).Bold(true).Render(fmt.Sprintf("%d%%", pct))+a.p.Muted(of))
	}
	for i := range lines {
		lines[i] = ui.Fit(lines[i], iw)
	}
	return lines
}

// resultLines is the last thing Claude said, as a labeled block of at most n lines.
func (a *App) resultLines(u transcript.Usage, iw, n int) []string {
	if u.Result == "" || n < 2 {
		return nil
	}
	lines := []string{a.heading("Last reply", "", "", iw)}
	wrapped := strings.Split(ansi.Wrap(u.Result, iw, ""), "\n")
	body := n - 1
	for i, l := range wrapped {
		if i == body-1 && len(wrapped) > body {
			l = ansi.Truncate(l, iw-1, "") + "…"
		}
		lines = append(lines, a.p.Plain(l))
		if i == body-1 {
			break
		}
	}
	return lines
}

// todayTokens adds up the tokens of the sessions that started today. ok is false when none has a known usage.
func (a *App) todayTokens() (n int, ok bool) {
	y, m, d := a.clock().Date()
	for _, t := range a.tasks {
		for _, s := range t.Sessions {
			if sy, sm, sd := s.Started.Date(); sy != y || sm != m || sd != d || s.Continued {
				continue // a continued run shares its session file with a later run
			}
			if u, known := a.useOf(s); known {
				n += u.Total()
				ok = true
			}
		}
	}
	return n, ok
}

// usageBlock is the USAGE part of the task page: every session of the task added up, and the context of the one selected.
func (a *App) usageBlock(t Task, iw int) []string {
	title := a.heading("Usage", "", "", iw)
	sum, known, dur := a.taskUse(t)
	live := liveCount(t)
	sessions := fmt.Sprintf("%d", t.Count)
	if live > 0 {
		sessions += fmt.Sprintf(" · %d live", live)
	}
	head := a.label("Sessions") + a.p.Plain(sessions)
	switch {
	case known == 0 && a.live != nil && a.usageBusy:
		return []string{title, head, a.p.Muted("Reading the session files…")}
	case known == 0:
		return []string{title, head, a.p.Muted("No session file found. Claude may have removed it.")}
	case known < len(t.Sessions):
		head += a.p.Muted(fmt.Sprintf("  (%d of %d have a file)", known, len(t.Sessions)))
	}
	if len(t.Sessions) > 0 {
		if u, ok := a.useOf(t.Sessions[clamp(a.sessCur, len(t.Sessions))]); ok {
			sum.Context = u.Context
		}
	}
	return append([]string{title, ui.Fit(head, iw)}, a.useLines(sum, dur, iw)...)
}

// usageLine is the usage of a task in one line, for short windows.
func (a *App) usageLine(t Task, iw int) string {
	sum, known, _ := a.taskUse(t)
	text := fmt.Sprintf("%d sessions", t.Count)
	if known == 0 {
		text += " · no session file"
	} else {
		text += fmt.Sprintf(" · %s tokens · %s", tokens(sum.Total()), modelNames(sum.Models))
		if len(t.Sessions) > 0 {
			if u, ok := a.useOf(t.Sessions[clamp(a.sessCur, len(t.Sessions))]); ok && u.Context > 0 {
				text += fmt.Sprintf(" · context %d%%", u.Percent())
			}
		}
	}
	return ui.Fit(a.p.Fg(a.p.T.Secondary).Bold(true).Render("Usage ")+a.p.Plain(text), iw)
}

// sessionDetail is the lines under the session table about the selected session: which prompt it got, its numbers and its last reply.
func (a *App) sessionDetail(s Sess, ver, iw, room int) []string {
	if room < 3 {
		return nil
	}
	u, ok := a.useOf(s)
	note := fmt.Sprintf("prompt v%d", ver)
	if s.Name != "" {
		note += " · " + s.Name
	}
	if s.Dir != "" {
		note += " · " + a.tilde(s.Dir)
	}
	lines := []string{a.heading(fmt.Sprintf("Run %d", s.Run), note, "", iw)}
	if !ok {
		return append(lines, a.p.Muted("No session file for this run."))
	}
	if iw >= wideAt { // the numbers on the left, the last reply beside them
		lw := min(52, iw*55/100)
		facts := a.useLines(u, u.Duration(), lw)
		reply := a.resultLines(u, iw-lw-4, max(room-1, len(facts)))
		lines = append(lines, besideLines(facts, reply, lw, 4, iw-lw-4)...)
		return lines[:min(len(lines), room)]
	}
	lines = append(lines, a.useLines(u, u.Duration(), iw)...)
	if room-len(lines) >= 4 {
		lines = append(lines, "")
		lines = append(lines, a.resultLines(u, iw, room-len(lines))...)
	}
	return lines[:min(len(lines), room)]
}
