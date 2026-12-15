package tui

import (
	"fmt"
	"slices"
	"sort"

	"orch/internal/tui/ui"
)

// projectsPanel lists the projects with what runs in each one. Projects that need you come first, then busy ones.
// Tasks with no project get a last row, so the rows add up to the task count.
func (a *App) projectsPanel(w, h int) string {
	names := slices.Clone(a.projectNames())
	stats := map[string]projectStats{}
	for _, n := range names {
		stats[n] = a.projectStats(n)
	}
	sort.SliceStable(names, func(i, j int) bool {
		x, y := stats[names[i]], stats[names[j]]
		if x.Needs != y.Needs {
			return x.Needs > y.Needs
		}
		return x.Working > y.Working
	})
	if len(a.projectTasks("")) > 0 {
		names = append(names, "")
		stats[""] = a.projectStats("")
	}
	nameW := 6
	for _, n := range names {
		nameW = max(nameW, min(len(n)+2, 20))
	}
	iw := w - 4
	var lines []string
	if len(names) == 0 {
		lines = []string{a.p.Muted("No projects yet. Open the Projects tab and press n.")}
	}
	for _, n := range names {
		st := stats[n]
		label, fg := n, a.p.T.TextStrong
		if n == "" {
			label, fg = "no project", a.p.T.TextMuted
		}
		busy, busyColor := a.nowText(st)
		line := a.p.Fg(fg).Bold(true).Render(ui.Fit(label, nameW)) + a.p.Fg(busyColor).Render(ui.Fit(busy, 15))
		if iw >= nameW+15+12 {
			next := a.p.Muted("—")
			if !st.NextRun.IsZero() {
				next = a.p.Fg(a.p.T.Info).Render(a.when(st.NextRun))
			}
			line += next
		}
		lines = append(lines, ui.Fit(line, iw))
	}
	return a.p.Panel(fmt.Sprintf("Projects · %d", len(a.projectNames())), window(lines, 0, h-2), w, h, false)
}

// homeBody is Home below the tiles: the activity list, and on a wide window the projects and the live output beside it.
func (a *App) homeBody(h int) string {
	if len(a.tasks) == 0 {
		return a.emptyView(h, "Activity")
	}
	if a.w < 100 {
		lines, sel := a.homeLines(a.w-4, true)
		return a.p.Panel("Activity", a.withFilter(window(lines, sel, h-2), h-2), a.w, h, true)
	}
	lw := a.w * 52 / 100
	rw := a.w - lw - 1 // the gutter
	lines, sel := a.homeLines(lw-4, true)
	left := a.p.Panel("Activity", a.withFilter(window(lines, sel, h-2), h-2), lw, h, true)
	top := 0
	if h >= 12 { // room for both: projects on top, live output below
		top = min(max(len(a.projectNames())+1, 1)+2, max(h*2/5, 5))
		top = min(top, h-6)
	}
	title, pre := a.preview(rw-4, h-top-2)
	live := a.p.Panel(title, pre, rw, h-top, false)
	if top == 0 {
		return ui.Beside(left, live)
	}
	return ui.Beside(left, a.projectsPanel(rw, top)+"\n"+live)
}

func (a *App) homeView(h int) string {
	if !a.homeList && len(a.tasks) > 0 {
		if f := a.filterText(); f != "" { // the board has no list to carry the filter line
			return a.boardView(h-1) + "\n" + ui.Fit(f, a.w)
		}
		return a.boardView(h)
	}
	return a.homeBody(h)
}
