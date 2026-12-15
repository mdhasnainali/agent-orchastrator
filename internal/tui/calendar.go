package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/task"
	"orch/internal/tui/ui"
)

// CalKind says what a calendar entry is.
type CalKind int

const (
	CalRun   CalKind = iota // a planned run of a task
	CalVault                // a dated task from the vault
	CalRan                  // a session that already ran
)

// CalEntry is one line of the calendar.
type CalEntry struct {
	At      time.Time
	Text    string
	Kind    CalKind
	State   ui.State // CalRan only
	Task    string   // task id; empty for vault tasks
	Overdue bool     // CalVault only: the date is before today
}

// calDay is everything that happens on one day.
type calDay struct {
	run, vault, late, ok, bad int
	list                      []CalEntry
}

func (d *calDay) total() int {
	if d == nil {
		return 0
	}
	return len(d.list)
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// weekStart is the Monday of t's week.
func weekStart(t time.Time) time.Time {
	return startOfDay(t).AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

func daysIn(first time.Time) int { return first.AddDate(0, 1, -1).Day() }

// addMonths moves by n months and keeps the day number when the month is long enough.
func addMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, t.Location())
	return first.AddDate(0, 0, min(t.Day(), daysIn(first))-1)
}

func sortEntries(es []CalEntry) {
	sort.SliceStable(es, func(i, j int) bool { return es[i].At.Before(es[j].At) })
}

func groupDays(es []CalEntry) map[string]*calDay {
	out := map[string]*calDay{}
	for _, e := range es {
		d := out[dayKey(e.At)]
		if d == nil {
			d = &calDay{}
			out[dayKey(e.At)] = d
		}
		d.list = append(d.list, e)
		switch {
		case e.Kind == CalRun:
			d.run++
		case e.Kind == CalVault && e.Overdue:
			d.late++
		case e.Kind == CalVault:
			d.vault++
		case e.State == ui.Failed:
			d.bad++
		default:
			d.ok++
		}
	}
	return out
}

func (a *App) today() time.Time {
	if a.nowFn != nil {
		return startOfDay(a.nowFn())
	}
	return startOfDay(time.Now())
}

func (a *App) clock() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

// ranEntries turns the sessions that already started into calendar entries.
func ranEntries(tasks []Task, from, to time.Time) []CalEntry {
	var out []CalEntry
	for _, t := range tasks {
		for _, s := range t.Sessions {
			if !s.Started.IsZero() && !s.Started.Before(from) && s.Started.Before(to) {
				out = append(out, CalEntry{At: s.Started, Text: t.ID + " " + t.Title, Kind: CalRan, State: s.State, Task: t.ID})
			}
		}
	}
	return out
}

// calDays groups the entries of [from, from+n days) by day. The result is cached until the data changes.
func (a *App) calDays(from time.Time, n int) map[string]*calDay {
	key := fmt.Sprintf("%s/%d/%d/%d", dayKey(from), n, a.snapGen, a.today().YearDay())
	if a.calCache != nil && a.calCacheKey == key {
		return a.calCache
	}
	to := from.AddDate(0, 0, n)
	var es []CalEntry
	if a.live != nil {
		es = Calendar(a.src, a.snap.Items, from, n, a.clock())
		es = append(es, ranEntries(a.tasks, from, to)...)
	} else {
		es = demoCalendar(from, n, a.clock())
	}
	sortEntries(es)
	a.calCache, a.calCacheKey = groupDays(es), key
	return a.calCache
}

func (a *App) calInit() {
	if a.calSel.IsZero() {
		a.calSel = a.today()
		a.calFrom = a.calSel
	}
}

func (a *App) calendarView(h int) string {
	a.calInit()
	if a.calList {
		return a.agendaView(h)
	}
	return a.monthView(h)
}

// sym picks the Unicode or the ASCII symbol.
func (a *App) sym(u, ascii string) string {
	if a.p.ASCII {
		return ascii
	}
	return u
}

// entryMark is the symbol and color of an entry.
func (a *App) entryMark(e CalEntry) (string, color.Color) {
	switch {
	case e.Kind == CalRun:
		return a.sym("◆", "@"), a.p.T.Info
	case e.Kind == CalVault && e.Overdue:
		return a.sym("○", "o"), a.p.T.Danger
	case e.Kind == CalVault:
		return a.sym("○", "o"), a.p.T.Warn
	}
	s, _, c := a.p.Badge(e.State)
	return s, c
}

type seg struct {
	t    string
	fg   color.Color
	bold bool
}

func (a *App) chips(d *calDay) []seg {
	if d == nil {
		return nil
	}
	var out []seg
	add := func(n int, sym string, c color.Color) {
		if n > 0 {
			if len(out) > 0 {
				out = append(out, seg{t: " "})
			}
			out = append(out, seg{t: fmt.Sprintf("%s%d", sym, n), fg: c})
		}
	}
	add(d.run, a.sym("◆", "@"), a.p.T.Info)
	add(d.vault, a.sym("○", "o"), a.p.T.Warn)
	add(d.late, a.sym("○", "o"), a.p.T.Danger)
	add(d.ok, a.sym("✓", "+"), a.p.T.OK)
	add(d.bad, a.sym("✗", "x"), a.p.T.Danger)
	return out
}

// tile draws segs inside w cells on a background, cut or padded to exactly w.
func (a *App) tile(segs []seg, w int, bg color.Color) string {
	var b strings.Builder
	used := 0
	for _, s := range segs {
		t := s.t
		if used+ansi.StringWidth(t) > w {
			t = ansi.Truncate(t, w-used, "")
		}
		used += ansi.StringWidth(t)
		b.WriteString(a.p.On(t, s.fg, bg, s.bold))
	}
	if used < w {
		b.WriteString(a.p.On(strings.Repeat(" ", w-used), nil, bg, false))
	}
	return b.String()
}

// cell is one day of the month grid: rowH lines, each exactly cw cells wide.
func (a *App) cell(day time.Time, info *calDay, cw, rowH int, sel, today, inMonth bool) []string {
	tw := cw - 1 // the last column is a gap between tiles
	n := info.total()
	var bg color.Color
	if inMonth {
		bg = a.p.Heat(n)
	}
	numFg := a.p.T.Text
	if bg != nil {
		numFg = a.p.T.TextStrong
	}
	if !inMonth {
		numFg = a.p.T.TextMuted
	}
	edgeL, edgeR := seg{t: " "}, seg{t: " "}
	if sel {
		l, r := a.sym("▌", "["), a.sym("▐", "]")
		edgeL, edgeR = seg{l, a.p.T.BorderFocus, true}, seg{r, a.p.T.BorderFocus, true}
	}
	num := seg{fmt.Sprintf("%2d", day.Day()), numFg, sel}
	dot := seg{t: " "}
	if today {
		// Solid badge (reverse video, so it also shows with NO_COLOR). The selection frame is a thin edge, so the two never look alike.
		num = seg{a.p.Fg(a.p.T.BorderFocus).Bold(true).Reverse(true).Render(fmt.Sprintf("%2d ", day.Day())), nil, false}
		dot = seg{}
	}
	room := tw - 2
	if rowH == 1 {
		room -= 3 // the day number shares the line
	}
	chips := a.chips(info)
	width := 0
	for _, c := range chips {
		width += ansi.StringWidth(c.t)
	}
	if width > room { // too many kinds for the tile: the total, so no count is cut in half
		chips = []seg{{t: fmt.Sprintf("×%d", info.total()), fg: a.p.T.Text}}
	}
	if !inMonth {
		for i := range chips {
			chips[i].fg = a.p.T.TextMuted
		}
	}
	line := func(mid []seg) string {
		inner := a.tile(mid, tw-2, bg)
		return a.p.On(edgeL.t, edgeL.fg, bg, edgeL.bold) + inner + a.p.On(edgeR.t, edgeR.fg, bg, edgeR.bold) + " "
	}
	if rowH == 1 {
		return []string{line(append([]seg{num, dot}, chips...))}
	}
	out := []string{line([]seg{num, dot}), line(chips)}
	for i := 0; len(out) < rowH; i++ {
		var mid []seg
		if info != nil && i < len(info.list) {
			e := info.list[i]
			sym, c := a.entryMark(e)
			if !inMonth {
				c = a.p.T.TextMuted
			}
			mid = []seg{{sym + " ", c, false}, {strings.TrimPrefix(e.Text, e.Task+" "), numFg, false}}
		}
		out = append(out, line(mid))
	}
	return out
}

var weekdayNames = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

func (a *App) legend(w int) string {
	var parts []string
	parts = append(parts,
		a.p.Fg(a.p.T.Info).Render(a.sym("◆", "@"))+a.p.Muted(" planned"),
		a.p.Fg(a.p.T.Warn).Render(a.sym("○", "o"))+a.p.Muted(" vault"),
		a.p.Fg(a.p.T.OK).Render(a.sym("✓", "+"))+a.p.Muted(" ran"),
		a.p.Fg(a.p.T.Danger).Render(a.sym("✗", "x"))+a.p.Muted(" failed"))
	line := strings.Join(parts, " ")
	if len(a.p.T.Heat) > 0 && !a.p.T.NoColor {
		line += a.p.Muted("  less ")
		for _, c := range a.p.T.Heat {
			line += a.p.On("  ", nil, c, false)
		}
		line += a.p.Muted(" more")
	}
	return ui.Fit(line, w)
}

func (a *App) dayWord(day time.Time) string {
	switch d := int(day.Sub(a.today()).Hours() / 24); {
	case d == 0:
		return "today"
	case d == 1:
		return "tomorrow"
	case d == -1:
		return "yesterday"
	case d > 0:
		return fmt.Sprintf("in %d days", d)
	default:
		return fmt.Sprintf("%d days ago", -d)
	}
}

// summary is "2 scheduled · 1 vault task" for a day.
func summary(d *calDay) string {
	if d.total() == 0 {
		return "nothing planned"
	}
	var p []string
	if d.run > 0 {
		p = append(p, fmt.Sprintf("%d scheduled", d.run))
	}
	if n := d.vault + d.late; n > 0 {
		p = append(p, fmt.Sprintf("%d vault %s", n, map[bool]string{true: "task", false: "tasks"}[n == 1]))
	}
	if d.ok > 0 {
		p = append(p, fmt.Sprintf("%d ran", d.ok))
	}
	if d.bad > 0 {
		p = append(p, fmt.Sprintf("%d failed", d.bad))
	}
	if d.late > 0 {
		p = append(p, fmt.Sprintf("%d overdue", d.late))
	}
	return strings.Join(p, " · ")
}

// entryLine is one entry as "07:30 ◆ T20 Morning brief      in 14h", exactly w cells wide.
func (a *App) entryLine(e CalEntry, w int, sel, marker bool) string {
	sym, c := a.entryMark(e)
	clock := "     "
	if e.Kind != CalVault {
		clock = e.At.Format("15:04")
	}
	status, sc := "", a.p.T.TextMuted
	switch {
	case e.Kind == CalRun && e.At.After(a.clock()):
		status = until(e.At.Sub(a.clock()))
	case e.Kind == CalVault && e.Overdue:
		status, sc = "overdue", a.p.T.Danger
	case e.Kind == CalRan:
		_, status, sc = a.p.Badge(e.State)
		status = strings.ToLower(status)
	}
	mk := " "
	if marker && sel {
		mk = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
	}
	textW := max(w-1-3-6-len(status)-1, 4)
	line := mk + a.p.Seg(" "+sym+" ", c, false, sel) + a.p.Seg(clock+" ", a.p.T.Info, false, sel) +
		a.p.Seg(plainFit(e.Text, textW), a.p.T.Text, sel, sel) + a.p.Seg(" "+status, sc, false, sel)
	return ui.PadTo(line, w, func(s string) string { return a.p.Seg(s, nil, false, sel) })
}

// dayLines is the detail of one day: the date, a summary, then its entries.
func (a *App) dayLines(day time.Time, info *calDay, w int) []string {
	lines := []string{
		a.p.Strong(day.Format("Monday, January 2")) + a.p.Muted(" · "+a.dayWord(day)),
		a.p.Muted(summary(info)), "",
	}
	if info.total() == 0 {
		if a.live != nil && !day.Before(a.today()) {
			lines = append(lines, a.p.Muted("Press  n  to add a task."))
		}
		return lines
	}
	for _, e := range info.list {
		lines = append(lines, a.entryLine(e, w, false, false))
	}
	return lines
}

func (a *App) monthView(h int) string {
	sel, today := a.calSel, a.today()
	first := time.Date(sel.Year(), sel.Month(), 1, 0, 0, 0, 0, sel.Location())
	gridStart := weekStart(first)
	weeks := ((int(first.Weekday())+6)%7 + daysIn(first) + 6) / 7
	data := a.calDays(gridStart, weeks*7)
	wide := a.w >= 100
	leftW := a.w
	if wide {
		leftW = min(a.w-40, 7*14+4)
	}
	inner := leftW - 4
	cw := min(inner/7, 14)
	ih := h - 2
	rowH := 1
	spare := 2 // blank line and legend under the grid
	if !wide {
		spare = 7 // a separator and the day below the grid
	}
	for r := 2; r <= 6 && ih >= 1+weeks*r+spare; r++ {
		rowH = r
	}
	tileH := rowH
	if rowH >= 3 {
		tileH = rowH - 1 // the last line of each week is a gap, so tiles do not touch
	}
	pad := strings.Repeat(" ", (inner-7*cw)/2)

	var grid []string
	var head string
	for i, n := range weekdayNames {
		c := a.p.T.TextMuted
		if int(today.Weekday()+6)%7 == i {
			c = a.p.T.BorderFocus
		}
		head += a.p.Fg(c).Bold(true).Render(ui.Fit(" "+n, cw))
	}
	grid = append(grid, pad+head)
	for wk := 0; wk < weeks; wk++ {
		rows := make([]string, tileH)
		for d := 0; d < 7; d++ {
			day := gridStart.AddDate(0, 0, wk*7+d)
			cell := a.cell(day, data[dayKey(day)], cw, tileH, dayKey(day) == dayKey(sel), dayKey(day) == dayKey(today), day.Month() == first.Month())
			for r := range rows {
				rows[r] += cell[r]
			}
		}
		for _, r := range rows {
			grid = append(grid, pad+r)
		}
		if tileH < rowH {
			grid = append(grid, "")
		}
	}
	title := "Calendar · Month · " + first.Format("January 2006")
	info := data[dayKey(sel)]
	if wide {
		left := append(grid, "", a.legend(inner))
		right := a.dayLines(sel, info, a.w-leftW-5)
		l := a.p.Panel(title, left, leftW, h, true)
		r := a.p.Panel("Day", window(right, 0, ih), a.w-leftW-1, h, false)
		return ui.Beside(l, r)
	}
	lines := append(grid, a.p.Muted(strings.Repeat("─", inner)))
	room := max(ih-len(lines), 0)
	lines = append(lines, window(a.dayLines(sel, info, inner), 0, room)...)
	return a.p.Panel(title, lines, a.w, h, true)
}

// agenda is the list view: days in order, each with its entries. Days without entries are skipped.
func (a *App) agenda() (lines []string, flat []CalEntry, selLine int) {
	w := a.w - 4
	const span = 90
	data := a.calDays(a.calFrom, span)
	for i := 0; i < span && len(lines) < 400; i++ {
		day := a.calFrom.AddDate(0, 0, i)
		info := data[dayKey(day)]
		if info.total() == 0 && i > 0 {
			continue
		}
		tile := a.p.On("  ", nil, a.p.Heat(info.total()), false)
		if a.p.Heat(info.total()) == nil {
			tile = "  "
		}
		word := day.Format("Mon Jan 2")
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, tile+" "+a.p.Strong(word)+a.p.Muted(" · "+a.dayWord(day)+" · "+summary(info)))
		if info.total() == 0 {
			continue
		}
		for _, e := range info.list {
			if len(flat) == a.calCur {
				selLine = len(lines)
			}
			flat = append(flat, e)
			lines = append(lines, a.entryLine(e, w, len(flat)-1 == a.calCur, true))
		}
	}
	return lines, flat, selLine
}

func (a *App) agendaView(h int) string {
	lines, flat, selLine := a.agenda()
	if c := clamp(a.calCur, len(flat)); c != a.calCur {
		a.calCur = c
		lines, _, selLine = a.agenda()
	}
	room := max(h-2-2, 1)
	body := window(lines, selLine, room)
	body = append(body, "", a.legend(a.w-4))
	return a.p.Panel("Calendar · List · from "+a.calFrom.Format("Mon Jan 2"), body, a.w, h, true)
}

func (a *App) calKey(m tea.KeyPressMsg) tea.Cmd {
	a.calInit()
	switch {
	case a.is(m, "today"):
		a.calSel, a.calFrom, a.calCur = a.today(), a.today(), 0
	case a.is(m, "view"), a.is(m, "back") && a.calList:
		if a.calList {
			if _, flat, _ := a.agenda(); len(flat) > 0 {
				a.calSel = startOfDay(flat[clamp(a.calCur, len(flat))].At)
			}
		} else {
			a.calFrom, a.calCur = a.calSel, 0
		}
		a.calList = !a.calList
	case a.is(m, "month"):
		d := 1
		if s := m.String(); s == "," || s == "pgup" {
			d = -1
		}
		a.calSel = addMonths(a.calSel, d)
		a.calFrom, a.calCur = a.calSel, 0
	case a.is(m, "new"):
		return a.openTaskForm(task.Task{At: a.calSel.Format("2006-01-02") + "T09:00"}, false)
	case a.is(m, "day-tasks"), !a.calList && a.is(m, "enter"):
		day := a.calSel
		if a.calList {
			if _, flat, _ := a.agenda(); len(flat) > 0 {
				day = startOfDay(flat[clamp(a.calCur, len(flat))].At)
			}
		}
		a.goTab(tabTasks)
		a.taskDay, a.taskCur, a.scope = day, 0, 0
	case a.calList:
		return a.agendaKey(m)
	case a.is(m, "cal-move"):
		d := map[string]int{"left": -1, "h": -1, "right": 1, "l": 1, "up": -7, "k": -7, "down": 7, "j": 7}[m.String()]
		a.calSel = a.calSel.AddDate(0, 0, d)
	}
	return nil
}

func (a *App) agendaKey(m tea.KeyPressMsg) tea.Cmd {
	_, flat, _ := a.agenda()
	switch {
	case a.is(m, "up"):
		a.calCur = clamp(a.calCur-1, len(flat))
	case a.is(m, "down"):
		a.calCur = clamp(a.calCur+1, len(flat))
	case a.is(m, "enter") && len(flat) > 0:
		e := flat[clamp(a.calCur, len(flat))]
		if e.Task == "" {
			return a.setToast("Vault task: " + e.Text)
		}
		for i, t := range a.tasks {
			if t.ID == e.Task {
				a.goTab(tabTasks)
				a.filter, a.scope = "", 0
				for n, v := range a.visibleTasks() {
					if v == i {
						a.taskCur = n
					}
				}
			}
		}
	}
	return nil
}
