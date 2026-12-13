// Package tui is the full-screen app. In M0b it shows fake data (`orch demo`).
package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/task"
	"orch/internal/tui/keys"
	"orch/internal/tui/theme"
	"orch/internal/tui/ui"
)

const (
	minW, minH = 60, 16
)

type mode int

const (
	mMain mode = iota
	mWatch
	mForm
	mDetail // narrow layout: the detail page of a task
)

type overlay int

const (
	oNone overlay = iota
	oHelp
	oPalette
	oConfirm
)

var tabNames = []string{"Home", "Tasks", "Calendar", "Learn"}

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
	learnCur  int
	watchT    int
	watchS    int

	calSel      time.Time // selected day
	calFrom     time.Time // first day of the list view
	calCur      int       // selected entry of the list view
	calList     bool      // list view instead of month view
	calCache    map[string]*calDay
	calCacheKey string
	snapGen     int
	nowFn       func() time.Time // tests set this; nil means the real clock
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
	if a.still || (a.tab > 1 && a.mode == mMain) || a.mode == mForm {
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
		a.apply(m)
		return a, tea.Batch(a.fetchLog(), a.startSpin())
	case pollMsg:
		return a, tea.Batch(a.load(), a.pollTick())
	case logMsg:
		a.logs[m.id] = m.lines
	case actionMsg:
		if a.live != nil && a.live.Only && m.err == nil { // `orch task new` is done once the task is saved
			if a.live.OnDone != nil {
				a.live.OnDone(m.toast)
			}
			return a, tea.Quit
		}
		if m.err != nil {
			a.fail = m.err.Error()
		} else if m.toast != "" {
			return a, tea.Batch(a.setToast(m.toast), a.load())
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
	case editedMsg, improvedMsg:
		a.formMsg(m)
	case tea.KeyPressMsg:
		if m.String() == "ctrl+c" && a.mode != mForm { // in the form, ctrl+c cancels the form like esc
			return a, tea.Quit
		}
		cmd := a.key(m)
		if a.quit {
			return a, tea.Quit
		}
		return a, tea.Batch(cmd, a.startSpin(), a.fetchLog())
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
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (a *App) render() string {
	if a.w < minW || a.h < minH {
		return fmt.Sprintf("Terminal too small.\nNeed %d×%d, now %d×%d.", minW, minH, a.w, a.h)
	}
	bodyH := a.h - 3
	var body string
	switch {
	case a.overlay == oHelp:
		body = a.helpView(bodyH)
	case a.overlay == oPalette:
		body = a.paletteView(bodyH)
	case a.overlay == oConfirm:
		body = a.confirmView(bodyH)
	default:
		body = a.screen(bodyH)
	}
	return a.header() + "\n" + body + "\n" + a.footer()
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
	case a.tab == 0:
		s = a.homeView(h)
	case a.tab == 1:
		s = a.tasksView(h)
	case a.tab == 2:
		s = a.calendarView(h)
	default:
		s = a.learnView(h)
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
		return []string{
			a.p.Fg(a.p.T.Danger).Bold(true).Render(msg),
			a.p.Muted("   Run  orch doctor  to check your Claude Code install.   [esc] dismiss")}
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
			tabs = append(tabs, a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("["+label+"]"))
		} else {
			tabs = append(tabs, a.p.Muted(label))
		}
	}
	left := " " + a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("orch") + "   " + strings.Join(tabs, "  ")
	var right string
	if a.mode == mWatch {
		right = a.p.Muted("watching " + a.tasks[a.watchT].ID)
	} else {
		parts := []string{}
		if needs > 0 {
			parts = append(parts, a.p.Fg(a.p.T.Warn).Render(fmt.Sprintf("%d needs you", needs)))
		}
		parts = append(parts, a.p.Fg(a.p.T.Working).Render(fmt.Sprintf("%d running", running)))
		dot := a.p.Fg(a.p.T.OK).Render("●")
		word := "daemon"
		if a.banner == 1 {
			dot = a.p.Fg(a.p.T.Warn).Render("▲")
		}
		right = strings.Join(parts, a.p.Muted(" · ")) + a.p.Muted(" · "+word+" ") + dot + " "
		if a.live != nil {
			dot, word = a.p.Fg(a.p.T.OK).Render("●"), "scheduler"
			if !a.daemon {
				dot, word = a.p.Fg(a.p.T.Warn).Render("○"), "scheduler off"
			}
			right = strings.Join(parts, a.p.Muted(" · ")) + a.p.Muted(" · "+word+" ") + dot + " "
		}
	}
	gap := max(a.w-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return ui.Fit(left+strings.Repeat(" ", gap)+right, a.w)
}

func (a *App) footerContext() string {
	switch {
	case a.mode == mForm:
		return "form"
	case a.mode == mWatch:
		return "watch"
	case a.tab == 2 && a.calList:
		return "agenda"
	case a.tab == 2:
		return "calendar"
	case a.tab > 1:
		return "other"
	case len(a.tasks) == 0:
		return "empty"
	case a.tab == 0:
		return "home"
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
	for _, spec := range keys.Footer[a.footerContext()] {
		if a.mode == mForm {
			break
		}
		id, label, _ := strings.Cut(spec, ":")
		h := keys.Get(id).Binding.Help()
		if label == "" {
			label = h.Desc
		}
		parts = append(parts, a.p.Fg(a.p.T.BorderFocus).Bold(true).Render(h.Key)+" "+a.p.Muted(label))
	}
	left := " " + strings.Join(parts, "   ")
	right := a.p.Muted("ctrl+p commands ")
	gap := a.w - ansi.StringWidth(left) - ansi.StringWidth(right)
	line1 := left
	if gap > 1 {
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
	} else if a.fail != "" {
		line2 = " " + a.p.Fg(a.p.T.Danger).Bold(true).Render("✗ "+strings.SplitN(a.fail, "\n", 2)[0]+"  (esc hides)")
	} else if a.toast != "" {
		line2 = " " + a.p.Fg(a.p.T.OK).Render("✓ "+a.toast)
	}
	return ui.Fit(line1, a.w) + "\n" + ui.Fit(line2, a.w)
}
