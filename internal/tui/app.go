// Package tui is the full-screen app. In M0b it shows fake data (`orch demo`).
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/task"
	"orch/internal/transcript"
	"orch/internal/tui/keys"
	"orch/internal/tui/theme"
	"orch/internal/tui/ui"
)

const (
	minW, minH = 60, 16
	slowPoll   = 10 * time.Second // how often data is read when no task list is on screen
)

type mode int

const (
	mMain mode = iota
	mWatch
	mForm
	mDetail  // narrow layout: the detail page of a task
	mProject // the project editor
	mTweak   // the tweak box: a new prompt for the last run
	mPrompts // every prompt version of a task
	mNotes   // the files of a goal: lessons, quizzes, results
)

type overlay int

const (
	oNone overlay = iota
	oHelp
	oPalette
	oConfirm
	oDeleteProject
)

// The tabs, in the order of the header. The number keys 1 to 5 follow this order.
const (
	tabHome = iota
	tabProjects
	tabTasks
	tabCalendar
	tabGoals
)

var tabNames = []string{"Home", "Projects", "Tasks", "Calendar", "Goals"}

// confirm is the question of a popup. No is the default; do runs on Yes.
type confirm struct {
	title string
	lines []string
	yes   string
	do    func() tea.Cmd
	no    func() // optional: what No (or esc) undoes
}

type spinMsg struct{}
type themeMsg struct{}
type toastMsg struct{ id int }

// App is the Bubble Tea model.
type App struct {
	p         ui.Painter
	stamp     string
	w, h      int
	tab       int
	mode      mode
	overlay   overlay
	tasks     []Task
	rows      []Row
	homeCur   int
	taskCur   int
	sessCur   int
	sessFoc   bool
	scope     int
	filter    string
	filtering bool
	banner    int
	toast     string
	toastID   int
	frame     int
	spinning  bool
	follow    bool
	scroll    int
	query     string
	palCur    int
	yes       bool
	fs        *formUI
	still     bool
	quit      bool
	live      *Live
	src       []task.Task
	logs      map[string][]string
	prevState map[string]ui.State
	loaded    bool
	fail      string
	errText   string
	nextRun   string
	dismissed bool
	daemon    bool
	snap      Snapshot
	projCur   int
	goalCur   int                  // selected row of the Goals tab
	nt        *notesUI             // the open notes reader, or nil
	projOpen  string               // the open project page; "" shows the list
	pe        *projEdit            // the open project editor, or nil
	repoInfo  map[string]repoState // layout and folder check per repo path; cleared when projects change
	watchT    int
	watchS    int
	usage     map[string]transcript.Usage // what each session used, by session id; filled for the task on screen
	nofile    map[string]bool             // sessions that have no file
	usageBusy bool                        // a read of session files is under way

	calSel      time.Time // selected day
	calFrom     time.Time // first day of the list view
	calCur      int       // selected entry of the list view
	calList     bool      // list view instead of month view
	taskDay     time.Time // Tasks tab shows only the tasks of this day; zero = all
	calCache    map[string]*calDay
	calCacheKey string
	snapGen     int
	nowFn       func() time.Time // tests set this; nil means the real clock

	homeList   bool     // Home shows the activity list instead of the board
	boardCol   int      // selected board column
	boardRow   int      // selected card in that column
	tw         *tweakUI // the open tweak box, or nil
	promptT    int      // the task whose prompts are shown
	promptFrom mode     // the mode to go back to from the prompts page
	watchFrom  mode     // the mode to go back to from the watch view
	formFrom   mode     // the mode to go back to from the task form
	backTo     int      // the tab the task page was opened from, plus 1 (Home or Goals); esc goes back there. 0: none
	ask        *confirm // the open confirmation popup, or nil

	errHidden string    // the load error you dismissed; it stays hidden until it changes or goes away
	errTasks  bool      // the load error is about the tasks folder, not about Claude
	badHidden bool      // you dismissed the "broken task file" banner
	loading   bool      // a load is under way
	reload    bool      // something changed while a load was under way: load once more
	lastLoad  time.Time // when the last load started
	logBusy   bool      // a `claude logs` call is under way
}

// New builds the demo app. Empty shows the empty state.
func New(empty bool) *App {
	a := &App{p: ui.Painter{T: theme.Load(), ASCII: os.Getenv("ORCH_ICONS") == "ascii"},
		stamp: theme.Stamp(), w: 100, h: 30, follow: true, still: ui.Still()}
	if !empty {
		a.tasks, a.rows = demoTasks(), demoRows()
	}
	return a
}

func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{a.startSpin(), tea.Tick(time.Second, func(time.Time) tea.Msg { return themeMsg{} })}
	if a.live != nil {
		cmds = append(cmds, a.load(), a.pollTick())
	}
	return tea.Batch(cmds...)
}

func (a *App) startSpin() tea.Cmd {
	if a.spinning || !a.animate() {
		return nil
	}
	a.spinning = true
	return tea.Tick(180*time.Millisecond, func(time.Time) tea.Msg { return spinMsg{} })
}

// animate is true only while a Working row can be seen.
func (a *App) animate() bool {
	if a.still || (a.tab != tabHome && !a.onTasks() && a.mode == mMain) || a.mode == mForm || a.mode == mProject {
		return false
	}
	for _, t := range a.tasks {
		for _, s := range t.Sessions {
			if s.State == ui.Working {
				return true
			}
		}
	}
	return false
}

func (a *App) setToast(s string) tea.Cmd {
	a.toast = s
	a.toastID++
	id := a.toastID
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return toastMsg{id} })
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = m.Width, m.Height
	case spinMsg:
		a.frame++
		a.spinning = false
		return a, a.startSpin()
	case themeMsg:
		if s := theme.Stamp(); s != a.stamp && a.p.T.Source != "none" {
			a.stamp = s
			a.p.T = theme.Load()
		}
		return a, tea.Tick(time.Second, func(time.Time) tea.Msg { return themeMsg{} })
	case loadedMsg:
		a.loading = false
		a.apply(m)
		cmds := []tea.Cmd{a.fetchLog(), a.fetchUsage(true), a.startSpin()}
		if a.reload {
			a.reload = false
			cmds = append(cmds, a.load())
		}
		return a, tea.Batch(cmds...)
	case usageMsg:
		a.usageBusy = false
		for id, u := range m.use {
			a.usage[id] = u
			delete(a.nofile, id)
		}
		for _, id := range m.missing {
			a.nofile[id] = true
		}
	case pollMsg:
		if a.tab == tabHome || a.onTasks() || time.Since(a.lastLoad) >= slowPoll {
			return a, tea.Batch(a.load(), a.pollTick())
		}
		return a, a.pollTick()
	case logMsg:
		a.logBusy = false
		a.logs[m.id] = m.lines
		if id := a.wantLog(); id != "" && id != m.id { // the selection moved while this one was read
			return a, a.fetchLog()
		}
	case actionMsg:
		if a.live != nil && a.live.Only && m.err == nil { // `orch task new` is done once the task is saved
			if a.live.OnDone != nil {
				a.live.OnDone(m.toast)
			}
			return a, tea.Quit
		}
		if m.err != nil && m.form != nil && a.mode != mForm { // the save failed: the form comes back with your text
			a.fs, a.mode = m.form, mForm
			m.form.err = strings.SplitN(m.err.Error(), "\n", 2)[0]
			return a, nil
		}
		if m.err != nil && m.goal != nil && a.mode == mMain { // the goal was not made: its form comes back
			a.pe, a.mode = m.goal, mProject
			m.goal.err = strings.SplitN(m.err.Error(), "\n", 2)[0]
			return a, nil
		}
		if m.trust != nil {
			return a, a.askTrust(*m.trust)
		}
		if m.err != nil {
			a.fail = m.err.Error()
		} else if m.toast != "" {
			return a, tea.Batch(a.setToast(m.toast), a.load())
		}
		return a, a.load()
	case attachDoneMsg:
		switch {
		case m.err != nil:
			a.fail = m.err.Error()
		case m.detached && m.background:
			return a, tea.Batch(a.setToast("Detached. The session keeps running. Press a to attach again."), a.load())
		case m.detached:
			return a, tea.Batch(a.setToast("Closed the chat. Its conversation is kept."), a.load())
		}
		return a, a.load()
	case reloadMsg:
		if m.err != nil {
			a.fail = m.err.Error()
		}
		return a, a.load()
	case toastMsg:
		if m.id == a.toastID {
			a.toast = ""
		}
	case tea.PasteMsg:
		if a.mode == mForm && a.fs != nil {
			a.formPaste(m.Content)
		}
		if a.mode == mProject && a.pe != nil {
			a.projectPaste(m.Content)
		}
		if a.mode == mTweak && a.tw != nil {
			a.tw.area.InsertString(m.Content)
		}
	case cloneDoneMsg:
		return a, a.projectCloned(m)
	case editedMsg, improvedMsg:
		a.formMsg(m)
	case tea.KeyPressMsg:
		if m.String() == "ctrl+c" && a.mode != mForm && a.mode != mProject && a.mode != mTweak { // in an editor, ctrl+c cancels it like esc
			return a, tea.Quit
		}
		cmd := a.key(m)
		if a.quit {
			return a, tea.Quit
		}
		return a, tea.Batch(cmd, a.startSpin(), a.fetchLog(), a.fetchUsage(false))
	}
	return a, nil
}

func (a *App) is(m tea.KeyPressMsg, id string) bool { return key.Matches(m, keys.Get(id).Binding) }

// typed returns the printable text of a key press, or "".
func typed(m tea.KeyPressMsg) string {
	if t := m.Key().Text; t != "" && !strings.ContainsAny(t, "\r\n\t") {
		return t
	}
	return ""
}

func (a *App) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	return v
}

func (a *App) render() string {
	if a.w < minW || a.h < minH {
		return fmt.Sprintf("Terminal too small.\nNeed %d×%d, now %d×%d.", minW, minH, a.w, a.h)
	}
	// Room to breathe: a blank line under the header and a one-cell margin at the sides, when they fit.
	pad, gap := 0, 0
	if a.w >= 102 {
		pad = 1
	}
	if a.h >= 36 { // below this the task page needs every line
		gap = 1
	}
	bodyH := a.h - 3 - gap
	a.w -= 2 * pad
	var body string
	switch {
	case a.overlay == oHelp:
		body = a.helpView(bodyH)
	case a.overlay == oPalette:
		body = a.paletteView(bodyH)
	case a.overlay == oConfirm, a.overlay == oDeleteProject:
		body = a.askView(bodyH)
	default:
		body = a.screen(bodyH)
	}
	a.w += 2 * pad
	if pad > 0 {
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			lines[i] = " " + ui.Fit(l, a.w-2) + " "
		}
		body = strings.Join(lines, "\n")
	}
	return a.header() + "\n" + strings.Repeat("\n", gap) + body + "\n" + a.footer()
}

func (a *App) screen(h int) string {
	banner := a.bannerLines()
	h -= len(banner)
	var s string
	switch {
	case a.mode == mForm:
		s = a.formView(h)
	case a.mode == mWatch:
		s = a.watchView(h)
	case a.mode == mProject:
		s = a.projectEditView(h)
	case a.mode == mTweak:
		s = a.tweakView(h)
	case a.mode == mPrompts:
		s = a.promptsView(h)
	case a.mode == mNotes:
		s = a.notesView(h)
	case a.tab == tabHome:
		s = a.homeView(h)
	case a.tab == tabProjects:
		s = a.projectsView(h)
	case a.tab == tabTasks:
		s = a.tasksView(h)
	case a.tab == tabGoals:
		s = a.goalsView(h)
	default:
		s = a.calendarView(h)
	}
	if n := strings.Count(s, "\n") + 1; n < h {
		s += strings.Repeat("\n", h-n)
	}
	for i := range banner {
		banner[i] = ui.Fit(banner[i], a.w)
	}
	if len(banner) > 0 {
		return strings.Join(banner, "\n") + "\n" + s
	}
	return s
}

func (a *App) bannerLines() []string {
	if a.mode == mForm {
		return nil
	}
	switch a.banner {
	case 1:
		return []string{
			a.p.Fg(a.p.T.Warn).Bold(true).Render(" ▲ Scheduler is not running. Scheduled tasks will not start."),
			a.p.Muted("   Run  orch daemon install  to start it at login.   [esc] dismiss")}
	case 2:
		msg := " ✗ Cannot read Claude sessions: `claude agents --json` failed (exit 1)."
		if a.live != nil {
			msg = " ✗ Cannot read Claude sessions: " + strings.SplitN(a.errText, "\n", 2)[0]
		}
		if a.errTasks {
			msg = " ✗ Cannot read the tasks folder: " + strings.SplitN(a.errText, "\n", 2)[0]
		}
		return []string{
			a.p.Fg(a.p.T.Danger).Bold(true).Render(msg),
			a.p.Muted("   Run  orch doctor  to check your Claude Code install.   [esc] dismiss")}
	}
	if bad := a.snap.Bad; len(bad) > 0 && !a.badHidden {
		return []string{
			a.p.Fg(a.p.T.Warn).Bold(true).Render(fmt.Sprintf(" ▲ %d task file(s) cannot be read, so they are not shown. First: %s: %v", len(bad), filepath.Base(bad[0].Path), bad[0].Err)),
			a.p.Muted("   Fix the file, or run  orch doctor  to list them all.   [esc] dismiss")}
	}
	return nil
}

func (a *App) counts() (needs, running int) {
	for _, t := range a.tasks {
		for _, s := range t.Sessions {
			switch s.State {
			case ui.Needs:
				needs++
			case ui.Working:
				running++
			}
		}
	}
	return
}

func (a *App) header() string {
	needs, running := a.counts()
	var tabs []string
	for i, n := range tabNames {
		label := n
		if i == 0 && needs > 0 {
			sym, _, _ := a.p.Badge(ui.Needs)
			label += fmt.Sprintf(" %s%d", sym, needs)
		}
		if i == a.tab && a.mode != mWatch {
			tabs = append(tabs, a.p.Fg(a.p.T.BorderFocus).Bold(true).Underline(true).Render(label))
		} else {
			tabs = append(tabs, a.p.Muted(label))
		}
	}
	left := " " + a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("orch") + "    " + strings.Join(tabs, "   ")
	// The right side, longest first; the first one that fits is shown. The scheduler state goes last.
	var rights []string
	if a.mode == mWatch {
		rights = []string{a.p.Muted("watching " + a.tasks[a.watchT].ID)}
	} else {
		run := a.p.Fg(a.p.T.Working).Render(fmt.Sprintf("%d running", running))
		dot, word := a.p.Fg(a.p.T.OK).Render("●"), "daemon"
		if a.banner == 1 {
			dot = a.p.Fg(a.p.T.Warn).Render("▲")
		}
		if a.live != nil {
			word = "scheduler"
			if !a.daemon {
				dot, word = a.p.Fg(a.p.T.Warn).Render("○"), "scheduler off"
			}
		}
		sep := a.p.Muted(" · ")
		state := a.p.Muted(word+" ") + dot
		rights = []string{run + sep + state, state, dot}
		if needs > 0 {
			rights = append([]string{a.p.Fg(a.p.T.Warn).Render(fmt.Sprintf("%d needs you", needs)) + sep + rights[0]}, rights...)
		}
	}
	right := ""
	for _, r := range rights {
		if ansi.StringWidth(left)+1+ansi.StringWidth(r)+1 <= a.w {
			right = r + " "
			break
		}
	}
	gap := max(a.w-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return ui.Fit(left+strings.Repeat(" ", gap)+right, a.w)
}

// keyHint is one footer hint: the key as a small chip, then what it does.
func (a *App) keyHint(key, label string) string {
	return a.p.On(" "+key+" ", a.p.T.TextStrong, a.p.T.Selection, false) + " " + a.p.Muted(label)
}

// section is a rule with a name, after a blank line unless it starts the list.
func (a *App) section(lines []string, name string, cw int) []string {
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	return append(lines, a.rule(name, cw))
}

func (a *App) footerContext() string {
	switch {
	case a.overlay == oHelp:
		return "help"
	case a.overlay == oPalette:
		return "palette"
	case a.overlay != oNone:
		return "confirm"
	case a.filtering:
		return "filter"
	case a.mode == mForm:
		return "form"
	case a.mode == mWatch:
		return "watch"
	case a.mode == mPrompts:
		return "prompts"
	case a.mode == mNotes && a.nt != nil && a.nt.read:
		return "note"
	case a.mode == mNotes:
		return "notes"
	case a.tab == tabCalendar && a.calList:
		return "agenda"
	case a.tab == tabCalendar:
		return "calendar"
	case a.tab == tabProjects && a.projOpen != "":
		return "project"
	case a.tab == tabProjects:
		return "projects"
	case a.tab == tabGoals:
		return "goals"
	case len(a.tasks) == 0:
		return "empty"
	case a.onBoard():
		return "board"
	case a.tab == tabHome:
		return "home"
	case a.mode == mDetail:
		return "detail"
	case a.w < 100 && a.mode == mMain:
		return "narrow"
	case a.sessFoc:
		return "sessions"
	}
	return "tasks"
}

func (a *App) footer() string {
	var parts []string
	if a.mode == mForm && a.fs != nil {
		parts = a.formFooter()
	}
	if a.mode == mProject && a.pe != nil {
		parts = a.projectFooter()
	}
	if a.mode == mTweak && a.tw != nil {
		parts = a.tweakFooter()
	}
	editing := a.mode == mForm || a.mode == mProject || a.mode == mTweak
	if a.overlay == oConfirm || a.overlay == oDeleteProject {
		k := a.keyHint
		parts = []string{k("←→", "choose"), k("enter", "select"), k("y", "yes"), k("esc", "no")}
	}
	for _, spec := range keys.Footer[a.footerContext()] {
		if editing {
			break
		}
		id, label, _ := strings.Cut(spec, ":")
		h := keys.Get(id).Binding.Help()
		if label == "" {
			label = h.Desc
		}
		parts = append(parts, a.keyHint(h.Key, label))
	}
	left := " " + strings.Join(parts, "   ")
	right := a.p.Muted("ctrl+p commands ")
	if n, ok := a.todayTokens(); ok {
		right = a.p.Muted(fmt.Sprintf("today · %s tokens · ", tokens(n))) + right
	}
	gap := a.w - ansi.StringWidth(left) - ansi.StringWidth(right)
	line1 := left
	if gap > 1 && !editing && a.overlay == oNone && !a.filtering { // only where ctrl+p works
		line1 += strings.Repeat(" ", gap) + right
	}
	line2 := a.p.Muted(" Demo data · nothing here is real")
	if a.live != nil {
		line2 = ""
		if a.nextRun != "" {
			line2 = a.p.Muted(" Next run: " + a.nextRun)
			if a.daemon {
				line2 = a.p.Muted(" Scheduler running · next run: " + a.nextRun)
			}
		}
	}
	if a.mode == mForm && a.fs != nil && (a.fs.err != "" || a.fs.armed) {
		line2 = " " + a.p.Fg(a.p.T.Danger).Bold(true).Render("✗ "+a.fs.err)
		if a.fs.armed {
			line2 = " " + a.p.Fg(a.p.T.Warn).Bold(true).Render("▲ Discard this task? Press esc again to discard it, or any other key to keep editing.")
		}
	} else if a.mode == mProject && a.pe != nil && (a.pe.err != "" || a.pe.armed) {
		line2 = " " + a.p.Fg(a.p.T.Danger).Bold(true).Render("✗ "+a.pe.err)
		if a.pe.armed {
			line2 = " " + a.p.Fg(a.p.T.Warn).Bold(true).Render("▲ Discard this "+a.pe.noun+"? Press esc again to discard it, or any other key to keep editing.")
		}
	} else if a.mode == mTweak && a.tw != nil && a.tw.err != "" {
		line2 = " " + a.p.Fg(a.p.T.Danger).Bold(true).Render("✗ "+a.tw.err)
	} else if a.fail != "" {
		line2 = " " + a.p.Fg(a.p.T.Danger).Bold(true).Render("✗ "+strings.SplitN(a.fail, "\n", 2)[0]+"  (esc hides)")
	} else if a.toast != "" {
		line2 = " " + a.p.Fg(a.p.T.OK).Render("✓ "+a.toast)
	}
	return ui.Fit(line1, a.w) + "\n" + ui.Fit(line2, a.w)
}
