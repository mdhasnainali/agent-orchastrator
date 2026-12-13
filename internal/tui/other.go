package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"orch/internal/tui/keys"
	"orch/internal/tui/ui"
)

func (a *App) watchView(h int) string {
	t := a.tasks[a.watchT]
	s := t.Sessions[a.watchS]
	iw := a.w - 4
	follow := "follow off"
	if a.follow {
		follow = "follow on"
	}
	title := fmt.Sprintf("Watching %s · %s · run %d · %s", t.ID, t.Title, s.Run, follow)
	head := a.sessionHead(Task{Model: t.Model, Effort: t.Effort, Project: t.Project}, Sess{State: s.State, Why: s.Why}, iw, h, false)
	var log []string
	for _, l := range a.logOf(s) {
		log = append(log, strings.Split(ansi.Wrap(l, iw, ""), "\n")...)
	}
	room := max(h-2-len(head), 1)
	off := max(len(log)-room, 0)
	if !a.follow {
		a.scroll = min(a.scroll, off)
		off = a.scroll
	}
	end := min(off+room, len(log))
	lines := head
	for _, l := range log[off:end] {
		lines = append(lines, a.logLine(l))
	}
	return a.p.Panel(title, lines, a.w, h, true)
}

func (a *App) center(block string, w, bh, h int) string {
	pad := strings.Repeat(" ", (a.w-w)/2)
	var out []string
	for i := 0; i < (h-bh)/2; i++ {
		out = append(out, "")
	}
	for _, l := range strings.Split(block, "\n") {
		out = append(out, pad+l)
	}
	return strings.Join(out, "\n")
}

func (a *App) helpView(h int) string {
	var entries []string
	for _, x := range keys.All {
		hp := x.Binding.Help()
		entries = append(entries, a.p.Strong(fmt.Sprintf("%-7s", hp.Key))+a.p.Muted(x.Name))
	}
	room := max(h-4, 1)
	var lines []string
	cols := (len(entries) + room - 1) / room
	colW := 30
	if cols > 1 && cols*colW > a.w-6 {
		cols = max((a.w-6)/colW, 1)
	}
	for r := 0; r < room; r++ {
		var line string
		for c := 0; c < cols; c++ {
			if i := c*room + r; i < len(entries) {
				line += ui.Fit(entries[i], colW)
			}
		}
		if strings.TrimSpace(ansi.Strip(line)) != "" {
			lines = append(lines, line)
		}
	}
	return a.p.Popup("Keys · esc closes", lines, a.w, h, min(a.w, cols*colW+6))
}

func (a *App) paletteView(h int) string {
	list := a.paletteList()
	cur := clamp(a.palCur, len(list))
	lines := []string{a.p.Muted("> ") + a.p.Plain(a.query+"▏"), a.p.Muted(strings.Repeat("─", 52))}
	room := max(h-8, 1)
	var rows []string
	for i, x := range list {
		x := x
		text := func(sel bool) string {
			return a.p.Seg(plainFit(x.Name, 41), a.p.T.Text, sel, sel) + a.p.Seg(fmt.Sprintf("%8s", x.Binding.Help().Key), a.p.T.TextMuted, false, sel)
		}
		rows = append(rows, ui.PadTo(a.p.Fg(a.p.T.BorderFocus).Render(map[bool]string{true: "▌", false: " "}[i == cur])+text(i == cur), 52, func(s string) string { return s }))
	}
	lines = append(lines, window(rows, cur, room)...)
	lines = append(lines, "", a.p.Muted(fmt.Sprintf("%d of %d commands", len(list), len(keys.All))))
	return a.p.Popup("Commands", lines, a.w, h, 58)
}

func (a *App) confirmView(h int) string {
	t, s, _ := a.current()
	no, yes := "[ No ]", "Yes, stop it"
	if a.yes {
		no, yes = "  No  ", "[ Yes, stop it ]"
	}
	lines := []string{
		a.p.Strong(fmt.Sprintf("Stop %s · %s?", a.tasks[t].ID, a.tasks[t].Title)),
		a.p.Plain("The session stops. Its chat stays in Claude,"),
		a.p.Plain("and you can open it again later."),
		"",
		"    " + a.p.Fg(a.p.T.Danger).Render(no) + "     " + a.p.Fg(a.p.T.Danger).Render(yes),
	}
	_ = s
	return a.p.Popup("Stop session", lines, a.w, h, 56)
}

var _ = ui.Needs
