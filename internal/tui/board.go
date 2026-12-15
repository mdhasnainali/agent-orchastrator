package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"orch/internal/tui/ui"
)

// The board columns, left to right.
const (
	colTodo = iota
	colWorking
	colReview
	colDone
	nCols
)

const (
	cardH   = 5 // a card is a box: border, title, id and project, state, border
	cardGap = 1 // blank lines between cards
	colGap  = 3 // blank cells between columns
)

var colNames = [nCols]string{"To do", "Working", "Review", "Done"}
var colStates = [nCols]ui.State{ui.Todo, ui.Working, ui.Review, ui.Done}

// onBoard is true when Home shows the board.
func (a *App) onBoard() bool { return a.tab == tabHome && !a.homeList && a.mode == mMain }

// column is the board column of a task, or -1 for a repeating task, which stays off the board.
func column(t Task) int {
	switch {
	case t.Repeat:
		return -1
	case liveCount(t) > 0:
		return colWorking
	case t.Status == "done":
		return colDone
	case t.Status == "review":
		return colReview
	}
	return colTodo
}

// runCount is how many runs the task had: the newest run number. A run of a task with two repos has two sessions.
func runCount(t Task) int {
	if len(t.Sessions) == 0 {
		return 0
	}
	return t.Sessions[0].Run
}

// latest is when the task last ran; zero when it never ran.
func latest(t Task) (at int64) {
	if len(t.Sessions) > 0 {
		at = t.Sessions[0].Started.UnixNano()
	}
	return at
}

// boardCols lists the task indexes of each column. Working puts the ones that need you first;
// To do puts planned tasks first, soonest first; the rest go newest run first.
func (a *App) boardCols() (cols [nCols][]int) {
	for i, t := range a.tasks {
		c := column(t)
		if c < 0 || !strings.Contains(strings.ToLower(t.ID+" "+t.Title), strings.ToLower(a.filter)) {
			continue
		}
		cols[c] = append(cols[c], i)
	}
	for c := range cols {
		ids := cols[c]
		sort.SliceStable(ids, func(x, y int) bool {
			p, q := a.tasks[ids[x]], a.tasks[ids[y]]
			if c == colWorking && (taskState(p) == ui.Needs) != (taskState(q) == ui.Needs) {
				return taskState(p) == ui.Needs
			}
			if c == colTodo && p.NextAt.IsZero() != q.NextAt.IsZero() {
				return !p.NextAt.IsZero()
			}
			if c == colTodo && !p.NextAt.IsZero() {
				return p.NextAt.Before(q.NextAt)
			}
			return latest(p) > latest(q)
		})
	}
	return cols
}

// boardTask is the task of the selected card.
func (a *App) boardTask() (int, bool) {
	ids := a.boardCols()[a.boardCol]
	if len(ids) == 0 {
		return 0, false
	}
	return ids[clamp(a.boardRow, len(ids))], true
}

// boardKey moves between cards and opens one. handled=false passes the key on to the task actions.
func (a *App) boardKey(m tea.KeyPressMsg) (tea.Cmd, bool) {
	cols := a.boardCols()
	switch {
	case a.is(m, "left"):
		a.boardCol = max(a.boardCol-1, 0)
	case a.is(m, "right"):
		a.boardCol = min(a.boardCol+1, nCols-1)
	case a.is(m, "up"):
		a.boardRow--
	case a.is(m, "down"):
		a.boardRow++
	case a.is(m, "enter"):
		if t, ok := a.boardTask(); ok {
			a.openTaskPage(t, 0)
		}
	default:
		return nil, false
	}
	a.boardRow = clamp(a.boardRow, len(cols[a.boardCol]))
	return nil, true
}

// cardState is the state line of a card: what it waits for, how its last run ended, or when it runs.
func (a *App) cardState(t Task, col int) (string, color.Color) {
	sym := func(s ui.State) string { x, _, _ := a.p.Badge(s); return x }
	last := Sess{}
	if len(t.Sessions) > 0 {
		last = t.Sessions[0]
	}
	switch col {
	case colWorking:
		if taskState(t) == ui.Needs {
			for _, s := range t.Sessions {
				if s.State == ui.Needs {
					return sym(ui.Needs) + " needs you · " + s.Age, a.p.T.Warn
				}
			}
		}
		return ui.Spinner(a.frame, a.still) + " working · " + last.Age, a.p.T.Working
	case colReview:
		if len(t.Sessions) == 0 {
			return sym(ui.Review) + " waiting for review", a.p.T.Secondary
		}
		_, word, c := a.p.Badge(last.State)
		if last.State == ui.Ready {
			word = "finished"
		}
		return sym(last.State) + " " + strings.ToLower(word) + " · " + last.Age + " ago", c
	case colDone:
		if len(t.Sessions) == 0 {
			return sym(ui.Done) + " done", a.p.T.TextMuted
		}
		return sym(ui.Done) + " done · last run " + last.Age + " ago", a.p.T.TextMuted
	}
	var parts []string
	if !t.NextAt.IsZero() {
		day := "Jan 2 15:04"
		if t.NextAt.Sub(a.clock()) < 6*24*time.Hour {
			day = "Mon 15:04"
		}
		parts = append(parts, sym(ui.Scheduled)+" "+t.NextAt.Format(day)+" · "+until(t.NextAt.Sub(a.clock())))
	}
	if n := runCount(t); n > 0 {
		parts = append(parts, fmt.Sprintf("%s ran %d×", a.sym("↺", "~"), n))
	}
	switch {
	case !t.NextAt.IsZero():
		return strings.Join(parts, " · "), a.p.T.Info
	case runCount(t) > 0:
		return parts[0] + " · sent back", a.p.T.Secondary
	}
	return sym(ui.Todo) + " not run yet", a.p.T.TextMuted
}

// card is one task as a box: the title, the id and project, then the state.
func (a *App) card(i, col, w int, sel bool) []string {
	t := a.tasks[i]
	iw := w - 4
	state, c := a.cardState(t, col)
	title := t.Title
	if sel { // a mark as well as the color, so the selection shows without color too
		title = a.sym("▶ ", "> ") + title
	}
	tc := a.p.T.TextStrong
	if col == colDone {
		tc = a.p.T.TextMuted
	}
	meta := t.ID
	if t.Project != "" {
		meta += " · " + t.Project
	}
	if n := runCount(t); n == 1 {
		meta += " · 1 run"
	} else if n > 1 {
		meta += fmt.Sprintf(" · %d runs", n)
	}
	lines := []string{
		a.p.Fg(tc).Bold(col != colDone).Render(plainFit(title, iw)),
		a.p.Muted(plainFit(meta, iw)),
		a.p.Fg(c).Render(plainFit(state, iw)),
	}
	return strings.Split(a.p.Panel("", lines, w, cardH, sel), "\n")
}

// columnLines is one column of the board: a header, then as many cards as fit, scrolled to the selected one.
func (a *App) columnLines(col int, ids []int, w, h int, header bool) []string {
	sel := col == a.boardCol
	blank := strings.Repeat(" ", w)
	var lines []string
	if header {
		sym, _, c := a.p.Badge(colStates[col])
		name := a.p.Fg(a.p.T.Text).Bold(true)
		if sel {
			name = a.p.Fg(a.p.T.BorderFocus).Bold(true).Underline(true)
		}
		label := a.p.Fg(c).Render(sym) + " " + name.Render(colNames[col]) + "  " + a.p.Muted(fmt.Sprint(len(ids)))
		if col == colWorking { // the cards that need you are part of the count: say how many
			needs := 0
			for _, i := range ids {
				if taskState(a.tasks[i]) == ui.Needs {
					needs++
				}
			}
			if needSym, _, _ := a.p.Badge(ui.Needs); needs > 0 {
				label += "  " + a.p.Fg(a.p.T.Warn).Render(fmt.Sprintf("%s %d", needSym, needs))
			}
		}
		lines = append(lines, ui.Fit(label, w), blank)
	}
	fit := max((h-len(lines)+cardGap)/(cardH+cardGap), 1)
	cur := clamp(a.boardRow, len(ids))
	first := 0
	if sel {
		first = max(0, min(cur-fit/2, len(ids)-fit))
	}
	if len(ids) == 0 {
		lines = append(lines, a.p.Muted(plainFit("Nothing here.", w)))
	}
	for n := first; n < len(ids) && n < first+fit; n++ {
		if n > first {
			lines = append(lines, blank)
		}
		lines = append(lines, a.card(ids[n], col, w, sel && n == cur)...)
	}
	for len(lines) < h {
		lines = append(lines, blank)
	}
	return lines[:h]
}

// boardView is Home's board. A narrow window shows one column at a time, with all columns named on top.
func (a *App) boardView(h int) string {
	cols := a.boardCols()
	iw := a.w
	if a.w < 100 {
		var tabs []string
		for c := range cols {
			_, _, fg := a.p.Badge(colStates[c])
			tabs = append(tabs, a.p.Seg(fmt.Sprintf(" %s %d ", colNames[c], len(cols[c])), fg, c == a.boardCol, c == a.boardCol))
		}
		head := ui.Fit(strings.Join(tabs, " ")+a.p.Muted("  ←→ column"), a.w)
		return head + "\n" + strings.Repeat(" ", a.w) + "\n" + strings.Join(a.columnLines(a.boardCol, cols[a.boardCol], iw, h-2, false), "\n")
	}
	cw := (iw - colGap*(nCols-1)) / nCols
	var blocks [nCols][]string
	for c := range cols {
		w := cw
		if c == nCols-1 {
			w = iw - (cw+colGap)*(nCols-1)
		}
		blocks[c] = a.columnLines(c, cols[c], w, h, true)
	}
	gap := strings.Repeat(" ", colGap)
	out := make([]string, h)
	for y := range out {
		row := []string{}
		for c := range blocks {
			row = append(row, blocks[c][y])
		}
		out[y] = strings.Join(row, gap)
	}
	return strings.Join(out, "\n")
}
