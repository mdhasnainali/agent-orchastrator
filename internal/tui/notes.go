package tui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"orch/internal/config"
	"orch/internal/goal"
	"orch/internal/report"
	"orch/internal/tui/ui"
)

const notesListW = 42 // width of the file list on a wide window

// notesUI is the Markdown reader: a goal's lessons, quizzes and results, or a task's reports and heads-up.
type notesUI struct {
	task   int // index into a.src
	files  func() []goal.Note
	cur    int  // selected file
	read   bool // the reader has the focus (always, on a narrow window, once a file is open)
	scroll int
}

func (a *App) openNotes(i int) tea.Cmd {
	if len(goal.Notes(config.ExpandHome(a.src[i].Dir))) == 0 {
		return a.setToast("No notes yet. The first session writes the plan; each part adds a lesson and quizzes.")
	}
	dir := config.ExpandHome(a.src[i].Dir)
	a.nt, a.mode = &notesUI{task: i, files: func() []goal.Note { return goal.Notes(dir) }}, mNotes
	return nil
}

// openReports shows the summary and heads-up of each finished run of task i (package report).
func (a *App) openReports(i int) tea.Cmd {
	if a.live == nil || i >= len(a.src) {
		return a.setToast("Reports need the real app.")
	}
	if a.src[i].Kind == "goal" {
		return a.openNotes(i)
	}
	reportFile, headsFile := report.Paths(a.cfg().TasksDir, a.src[i].ID)
	files := func() []goal.Note {
		var out []goal.Note
		for _, n := range []goal.Note{{Label: "Heads up", Path: headsFile}, {Label: "Reports", Path: reportFile}} {
			if _, err := os.Stat(n.Path); err == nil {
				out = append(out, n)
			}
		}
		return out
	}
	if len(files()) == 0 {
		return a.setToast("No report yet. When a run of " + a.src[i].ID + " finishes, its summary and heads-up are saved here.")
	}
	a.nt, a.mode = &notesUI{task: i, files: files}, mNotes
	return nil
}

func (a *App) notes() []goal.Note { return a.nt.files() }

func (a *App) notesKey(m tea.KeyPressMsg) tea.Cmd {
	nt, files := a.nt, a.notes()
	if nt.task >= len(a.src) || len(files) == 0 {
		a.mode, a.nt = mMain, nil
		return nil
	}
	nt.cur = clamp(nt.cur, len(files))
	page := max(a.h-10, 5)
	switch s := m.String(); {
	case nt.read && (a.is(m, "back") || a.is(m, "left") || a.is(m, "focus")):
		nt.read = false
	case a.is(m, "back"):
		a.mode, a.nt = mMain, nil
	case !nt.read && (a.is(m, "enter") || a.is(m, "right") || a.is(m, "focus")):
		nt.read = true
	case !nt.read && a.is(m, "up"):
		nt.cur, nt.scroll = clamp(nt.cur-1, len(files)), 0
	case !nt.read && a.is(m, "down"):
		nt.cur, nt.scroll = clamp(nt.cur+1, len(files)), 0
	case a.is(m, "up"):
		nt.scroll = max(nt.scroll-1, 0)
	case a.is(m, "down"):
		nt.scroll++
	case s == "pgup":
		nt.scroll = max(nt.scroll-page, 0)
	case s == "pgdown", s == "space", s == " ":
		nt.scroll += page
	case s == "g" || s == "home":
		nt.scroll = 0
	}
	return nil
}

func (a *App) notesView(h int) string {
	nt, files := a.nt, a.notes()
	if len(files) == 0 {
		return a.p.Panel("Notes", []string{a.p.Muted("No notes yet.")}, a.w, h, true)
	}
	nt.cur = clamp(nt.cur, len(files))
	title := a.src[nt.task].ID + " · " + a.src[nt.task].Title
	wide := a.w >= 100
	if !wide && nt.read {
		return a.noteReader(files[nt.cur], a.w, h, true)
	}
	listW := a.w
	if wide {
		listW = notesListW
	}
	list := a.p.Panel(title, window(a.noteList(files, listW-4), a.noteRow(files), h-2), listW, h, !nt.read)
	if !wide {
		return list
	}
	return ui.Beside(list, a.noteReader(files[nt.cur], a.w-listW-1, h, nt.read))
}

// noteList is the files, grouped under the name of their part.
func (a *App) noteList(files []goal.Note, w int) []string {
	var lines []string
	part := "-"
	for i, n := range files {
		if n.Part != part {
			part = n.Part
			if part != "" {
				lines = append(lines, "", a.p.Fg(a.p.T.Secondary).Bold(true).Render(ui.Fit(part, w)))
			}
		}
		sel := i == a.nt.cur
		marker := " "
		if sel {
			marker = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
		}
		result, c := "", a.p.T.TextMuted
		switch n.Pass {
		case "PASS":
			c = a.p.T.OK
		case "FAIL":
			c = a.p.T.Danger
		}
		if n.Score != "" || n.Pass != "" {
			result = strings.TrimSpace(n.Score + " " + n.Pass)
		}
		labelW := max(w-2-len(result)-1, 4)
		lines = append(lines, marker+a.p.Seg(" "+ui.Fit(n.Label, labelW), a.p.T.Text, sel, sel)+a.p.Seg(" "+result, c, false, sel))
	}
	return lines
}

// noteRow is the line of the selected file in noteList, so the window keeps it on screen.
func (a *App) noteRow(files []goal.Note) int {
	row, part := 0, "-"
	for i, n := range files {
		if n.Part != part {
			part = n.Part
			if part != "" {
				row += 2
			}
		}
		if i == a.nt.cur {
			return row
		}
		row++
	}
	return row
}

// noteReader shows one Markdown file, wrapped to the panel, with headings in color.
func (a *App) noteReader(n goal.Note, w, h int, focused bool) string {
	lines := a.markdownFile(n.Path, w-2)
	room := max(h-2, 1)
	a.nt.scroll = min(a.nt.scroll, max(len(lines)-room, 0))
	title := n.Label
	if n.Part != "" {
		title = n.Part + " › " + n.Label
	}
	if len(lines) > room {
		title += " · " + percent(a.nt.scroll+room, len(lines))
	}
	return a.p.Panel(title, lines[a.nt.scroll:min(a.nt.scroll+room, len(lines))], w, h, focused)
}

func percent(n, total int) string {
	if total == 0 {
		return "100%"
	}
	return fmt.Sprintf("%d%%", min(n*100/total, 100))
}
