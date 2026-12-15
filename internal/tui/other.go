package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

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

// helpView lists every key. Columns go top to bottom; a window too short for all of them scrolls.
func (a *App) helpView(h int) string {
	const colW = 40 // 37 for the entry, 3 for the gap to the next column
	var entries []string
	for _, x := range a.actions() {
		entries = append(entries, ui.Fit(ui.Fit(a.p.Strong(fmt.Sprintf("%-8s", x.Binding.Help().Key))+a.p.Muted(x.Name), colW-3), colW))
	}
	cols := max(min((a.w-6)/colW, 2), 1)
	rows := (len(entries) + cols - 1) / cols
	var lines []string
	for r := 0; r < rows; r++ {
		line := ""
		for c := 0; c < cols; c++ {
			if i := c*rows + r; i < len(entries) {
				line += entries[i]
			}
		}
		lines = append(lines, line)
	}
	if room := max(h-4, 2); rows > room {
		a.scroll = min(a.scroll, rows-(room-1))
		lines = append(lines[a.scroll:a.scroll+room-1], a.p.Muted(fmt.Sprintf("↑↓ scroll · line %d of %d", a.scroll+room-1, rows)))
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
	lines = append(lines, "", a.p.Muted(fmt.Sprintf("%d of %d commands", len(list), len(a.actions()))))
	return a.p.Popup("Commands", lines, a.w, h, 58)
}

// askView draws the open question. No is marked first, so enter alone never confirms.
func (a *App) askView(h int) string {
	q := a.ask
	no, yes := "[ No ]", q.yes
	if a.yes {
		no, yes = "  No  ", "[ "+q.yes+" ]"
	}
	lines := append(slices.Clone(q.lines), "", "    "+a.p.Fg(a.p.T.Danger).Render(no)+"     "+a.p.Fg(a.p.T.Danger).Render(yes))
	return a.p.Popup(q.title, lines, a.w, h, 62)
}
