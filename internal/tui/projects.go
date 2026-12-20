package tui

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/runner"
	"orch/internal/tui/ui"
)

// repoState is what the Projects tab shows about a repo folder.
type repoState struct {
	layout  string // bare | clone | "" (not a git repo)
	missing bool
}

// editable is a form the side-by-side editor can show: the project form or the goal form.
type editable interface {
	Fields() []form.Field
	Val(id string) string
	Selected(fl form.Field) (int, form.Opt)
	Step(fl form.Field, d int)
	Set(id, val string)
	Do(id string) string
	HintFor(fl form.Field) string
	Summary() []string
	Check() error
	Dirty() bool
}

// projEdit is the project form, or the goal form, on screen.
type projEdit struct {
	ed       editable
	f        *form.ProjectForm // the project form; nil for a goal
	g        *form.GoalForm    // the goal form; nil for a project
	title    string
	noun     string            // "project" or "goal", for the discard question
	sections map[string]string // field id -> the name of the section that starts at it
	save     func() tea.Cmd
	cur      string // a field id, or idSave / idCancel
	inputs   map[string]*lineInput
	area     textarea.Model // the one many-line field (a goal's instructions)
	areaW    int
	armed    bool     // esc was pressed once with unsaved changes
	err      string   // the problem found by the last Save
	steps    []string // repos still to set up (clone, worktrunk, claude) before the project is saved
}

// cloneDoneMsg comes back when the terminal is ours again after a git clone.
type cloneDoneMsg struct {
	repo string
	err  error
}

func (a *App) projectNames() []string { return a.cfg().ProjectNames() }

// repoStateOf checks a repo folder once and remembers the answer until the projects change.
// The demo has no real folders, so it only shows what the config says.
func (a *App) repoStateOf(r config.Repo) repoState {
	if s, ok := a.repoInfo[r.Path]; ok {
		return s
	}
	s := repoState{layout: r.Layout}
	if a.live != nil {
		if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
			s.missing = true
		} else if s.layout == "" {
			s.layout = runner.DetectLayout(r.Path)
		}
	}
	if a.repoInfo == nil {
		a.repoInfo = map[string]repoState{}
	}
	a.repoInfo[r.Path] = s
	return s
}

func (a *App) tilde(path string) string { return config.Tilde(path) }

func (a *App) projectTasks(name string) []Task {
	var out []Task
	for _, t := range a.tasks {
		if t.Project == name {
			out = append(out, t)
		}
	}
	return out
}

// projectStats is the short summary of a project: what the list shows and the top of the project page.
type projectStats struct {
	Repos, Tasks, Done, Working, Needs int
	LastActive, LastFinished, NextRun  time.Time
}

// projectStats counts from what is on screen. "Finished" is the start time of the latest run that
// ended well, because Claude does not tell when a run ended.
func (a *App) projectStats(name string) projectStats {
	p, _ := a.cfg().Project(name)
	st := projectStats{Repos: len(p.Repos)}
	for _, t := range a.projectTasks(name) {
		st.Tasks++
		if t.Done {
			st.Done++
		}
		if !t.NextAt.IsZero() && (st.NextRun.IsZero() || t.NextAt.Before(st.NextRun)) {
			st.NextRun = t.NextAt
		}
		for _, x := range t.Sessions {
			switch x.State {
			case ui.Working:
				st.Working++
			case ui.Needs:
				st.Needs++
			case ui.Ready:
				if x.Started.After(st.LastFinished) {
					st.LastFinished = x.Started
				}
			}
			if x.Started.After(st.LastActive) {
				st.LastActive = x.Started
			}
		}
	}
	return st
}

// when says a time in short words: "5h ago", "in 2d", "Dec 3" for old dates, "—" for none.
func (a *App) when(t time.Time) string {
	now := a.clock()
	switch {
	case t.IsZero():
		return "—"
	case t.After(now):
		return until(t.Sub(now))
	case now.Sub(t) > 30*24*time.Hour:
		return t.Format("Jan 2")
	case now.Sub(t) < time.Minute:
		return "now"
	}
	return ago(now.Sub(t)) + " ago"
}

// nowText is the "busy" cell: runs that need you, then runs that work.
func (a *App) nowText(st projectStats) (string, color.Color) {
	switch {
	case st.Needs > 0:
		sym, _, c := a.p.Badge(ui.Needs)
		return fmt.Sprintf("%s %d needs you", sym, st.Needs), c
	case st.Working > 0:
		sym, _, c := a.p.Badge(ui.Working)
		return fmt.Sprintf("%s %d working", sym, st.Working), c
	}
	return "—", a.p.T.TextMuted
}

// projectTable is the list: a header and one short row per project. Columns that do not fit are left out,
// least important first.
func (a *App) projectTable(names []string, w int) []string {
	type col struct {
		head string
		w    int
		cell func(name string, st projectStats) (string, color.Color)
	}
	nameW := 7
	for _, n := range names {
		nameW = max(nameW, min(len(n)+2, 26))
	}
	text := func(f func(projectStats) string) func(string, projectStats) (string, color.Color) {
		return func(_ string, st projectStats) (string, color.Color) { return f(st), a.p.T.Text }
	}
	cols := map[string]col{
		"project": {"Project", nameW, func(n string, _ projectStats) (string, color.Color) { return n, a.p.T.TextStrong }},
		"repos":   {"Repos", 7, text(func(st projectStats) string { return fmt.Sprint(st.Repos) })},
		"tasks": {"Tasks", 12, text(func(st projectStats) string {
			if st.Done > 0 {
				return fmt.Sprintf("%d · %d done", st.Tasks, st.Done)
			}
			return fmt.Sprint(st.Tasks)
		})},
		"now":      {"Now", 15, func(_ string, st projectStats) (string, color.Color) { return a.nowText(st) }},
		"activity": {"Last activity", 15, text(func(st projectStats) string { return a.when(st.LastActive) })},
		"finished": {"Last finished", 15, text(func(st projectStats) string { return a.when(st.LastFinished) })},
		"next": {"Next run", 12, func(_ string, st projectStats) (string, color.Color) {
			if st.NextRun.IsZero() {
				return "—", a.p.T.TextMuted
			}
			return a.when(st.NextRun), a.p.T.Info
		}},
	}
	// Order of importance, and the order on screen.
	priority := []string{"project", "repos", "activity", "next", "tasks", "now", "finished"}
	display := []string{"project", "repos", "tasks", "now", "activity", "finished", "next"}
	room, use := w-2, map[string]bool{}
	for _, id := range priority {
		if cols[id].w <= room {
			use[id], room = true, room-cols[id].w
		}
	}
	var shown []col
	for _, id := range display {
		if use[id] {
			shown = append(shown, cols[id])
		}
	}
	head := "  "
	for _, c := range shown {
		head += a.p.Muted(ui.Fit(c.head, c.w))
	}
	lines := []string{head}
	for i, n := range names {
		sel, st := i == a.projCur, a.projectStats(n)
		marker := " "
		if sel {
			marker = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
		}
		row := marker + a.p.Seg(" ", nil, false, sel)
		for k, c := range shown {
			t, fg := c.cell(n, st)
			row += a.p.Seg(ui.Fit(t, c.w), fg, k == 0, sel)
		}
		lines = append(lines, row+a.p.Seg(strings.Repeat(" ", max(room, 0)), nil, false, sel))
	}
	return lines
}

// projectSummary is the top of the project page.
func (a *App) projectSummary(name string, w int) []string {
	p, _ := a.cfg().Project(name)
	st := a.projectStats(name)
	label := func(l string) string { return a.p.Muted(ui.Fit(l, 10)) }
	tasks := fmt.Sprintf("%d", st.Tasks)
	for _, x := range []struct {
		n    int
		word string
	}{{st.Done, "done"}, {st.Working, "working"}, {st.Needs, "need you"}} {
		if x.n > 0 {
			tasks += fmt.Sprintf(" · %d %s", x.n, x.word)
		}
	}
	full := func(t time.Time) string {
		if t.IsZero() {
			return "—"
		}
		return a.when(t) + " (" + t.Format("Jan 2 15:04") + ")"
	}
	var defaults []string
	for _, kv := range [][2]string{{"model", form.ModelLabel(p.Model)}, {"effort", p.Effort}, {"permission", p.Permission}} {
		if kv[1] != "" {
			defaults = append(defaults, kv[0]+" "+kv[1])
		}
	}
	if len(defaults) == 0 {
		defaults = []string{"none, Claude Code's own settings"}
	}
	lines := []string{
		label("Tasks") + a.p.Plain(tasks),
		label("Activity") + a.p.Plain("last run "+full(st.LastActive)+" · last finished "+a.when(st.LastFinished)+" · next run "+full(st.NextRun)),
		label("Defaults") + a.p.Plain(strings.Join(defaults, " · ")),
		"",
		a.heading("Repos", "", "", w),
	}
	names := p.RepoNames()
	nameW := 4
	for _, n := range names {
		nameW = max(nameW, len(n))
	}
	for _, n := range names {
		r := p.Repos[n]
		rs := a.repoStateOf(r)
		word, c := map[string]string{runner.LayoutBare: "bare", runner.LayoutClone: "clone", "": "no git"}[rs.layout], a.p.T.Info
		path := a.p.Plain(a.tilde(r.Path))
		switch {
		case rs.missing:
			word, c, path = "missing", a.p.T.Danger, a.p.Fg(a.p.T.Danger).Render(a.tilde(r.Path))
		case a.live == nil && rs.layout == "":
			word, c = "—", a.p.T.TextMuted // the demo does not look at folders
		case rs.layout == "":
			c = a.p.T.TextMuted
		}
		line := "  " + a.p.Fg(a.p.T.Secondary).Bold(true).Render(ui.Fit(n, nameW)) + "  " + a.p.Fg(c).Render(ui.Fit(word, 7)) + path
		if r.Prefix != "" {
			line += a.p.Muted("  prefix " + r.Prefix)
		}
		if r.Remote != "" {
			line += a.p.Muted("  from " + r.Remote)
		}
		lines = append(lines, ui.Fit(line, w))
	}
	for i := range lines {
		lines[i] = ui.Fit(lines[i], w)
	}
	return lines
}

// projectsView is the list, or the project page when one is open.
func (a *App) projectsView(h int) string {
	names := a.projectNames()
	if a.projOpen != "" && !slices.Contains(names, a.projOpen) {
		a.projOpen = ""
	}
	if a.projOpen != "" {
		return a.projectPage(a.projOpen, h)
	}
	if len(names) == 0 {
		return a.p.Panel("Projects", []string{
			a.p.Muted("No projects yet."), "",
			a.p.Plain("Press n to add one. A project is a name for one or more git repos."),
			a.p.Muted("A task can also run with no project: it then has its own folder."),
		}, a.w, h, true)
	}
	a.projCur = clamp(a.projCur, len(names))
	table := a.projectTable(names, a.w-4)
	return a.p.Panel(fmt.Sprintf("Projects · %d", len(names)), append(table[:1], window(table[1:], a.projCur, h-3)...), a.w, h, true)
}

// projectPage is one project: a summary on top, and below it the tasks of the project. The tasks use the
// same list, detail and keys as the Tasks tab.
func (a *App) projectPage(name string, h int) string {
	if a.mode == mDetail { // a narrow window shows one task on the whole screen
		return a.tasksView(h)
	}
	lines := a.projectSummary(name, a.w-4)
	top := min(len(lines)+2, max(h/2, 5))
	summary := a.p.Panel("Projects › "+name, window(lines, 0, top-2), a.w, top, false)
	return summary + "\n" + a.tasksView(h-top)
}

func (a *App) projectKey(m tea.KeyPressMsg) tea.Cmd {
	names := a.projectNames()
	switch {
	case a.is(m, "up"):
		a.projCur = clamp(a.projCur-1, len(names))
	case a.is(m, "down"):
		a.projCur = clamp(a.projCur+1, len(names))
	case a.is(m, "enter") && len(names) > 0:
		a.projOpen, a.taskCur, a.scope, a.sessFoc, a.filter = names[clamp(a.projCur, len(names))], 0, 0, false, ""
	case a.is(m, "new"):
		return a.openProjectEditor("")
	case a.is(m, "edit") && len(names) > 0:
		return a.openProjectEditor(names[clamp(a.projCur, len(names))])
	case a.is(m, "stop") && len(names) > 0:
		name := names[clamp(a.projCur, len(names))]
		lines := []string{a.p.Strong("Delete project " + name + " for good?")}
		if n := len(a.projectTasks(name)); n > 0 {
			lines = append(lines, a.p.Fg(a.p.T.Warn).Render(fmt.Sprintf("%d task(s) use it. They cannot run until you pick another project.", n)))
		}
		lines = append(lines, a.p.Plain("It is removed from config.yaml. You cannot undo this."), a.p.Plain("Your repo folders stay."))
		a.overlay, a.yes = oDeleteProject, false
		a.ask = &confirm{"Delete project", lines, "Yes, delete it", func() tea.Cmd { return a.deleteProject(name) }, nil}
	}
	return nil
}

func (a *App) openProjectEditor(name string) tea.Cmd {
	var detect func(string) string
	if a.live != nil {
		detect = runner.DetectLayout
	}
	f := form.NewProject(a.cfg(), name, detect)
	f.Demo = a.live == nil
	title := "New project"
	if name != "" {
		title = "Edit project · " + name
	}
	a.pe, a.mode = &projEdit{ed: f, f: f, title: title, noun: "project", save: a.projectSave, cur: "name", inputs: map[string]*lineInput{},
		sections: map[string]string{"name": "Project", "model_family": "Defaults for new tasks"}}, mProject
	return nil
}

func (pe *projEdit) ids() []string {
	var out []string
	for _, fl := range pe.ed.Fields() {
		out = append(out, fl.ID)
	}
	return append(out, idSave, idCancel)
}

func (pe *projEdit) field(id string) (form.Field, bool) {
	for _, fl := range pe.ed.Fields() {
		if fl.ID == id {
			return fl, true
		}
	}
	return form.Field{}, false
}

func (pe *projEdit) input(id string) *lineInput {
	if pe.inputs[id] == nil {
		pe.inputs[id] = newLine(pe.ed.Val(id))
	}
	return pe.inputs[id]
}

func (pe *projEdit) move(d int) {
	ids := pe.ids()
	i := slices.Index(ids, pe.cur)
	pe.cur = ids[(max(i, 0)+d+len(ids))%len(ids)]
}

func (a *App) projectEditKey(m tea.KeyPressMsg) tea.Cmd {
	pe := a.pe
	s := m.String()
	pe.err = ""
	if pe.armed {
		if s == "esc" || s == "ctrl+c" {
			a.mode, a.pe = mMain, nil
			return nil
		}
		pe.armed = false
	}
	switch s {
	case "esc", "ctrl+c":
		if pe.ed.Dirty() {
			pe.armed = true
		} else {
			a.mode, a.pe = mMain, nil
		}
		return nil
	case "tab":
		pe.move(1)
		return nil
	case "shift+tab":
		pe.move(-1)
		return nil
	}
	if pe.cur == idSave || pe.cur == idCancel {
		switch s {
		case "left", "right", "h", "l":
			pe.cur = map[bool]string{true: idCancel, false: idSave}[pe.cur == idSave]
		case "up", "k":
			pe.move(-1)
		case "enter", "space", " ":
			if pe.cur == idCancel {
				a.mode, a.pe = mMain, nil
				return nil
			}
			return pe.save()
		}
		return nil
	}
	fl, ok := pe.field(pe.cur)
	if !ok {
		pe.cur = pe.ids()[0]
		return nil
	}
	switch fl.Kind {
	case form.Choice:
		switch s {
		case "left", "h":
			pe.ed.Step(fl, -1)
		case "right", "l", "space", " ":
			pe.ed.Step(fl, 1)
		case "up", "k":
			pe.move(-1)
		case "down", "j", "enter":
			pe.move(1)
		}
	case form.Action:
		switch s {
		case "enter", "space", " ":
			pe.cur, pe.inputs = pe.ed.Do(fl.ID), map[string]*lineInput{} // values moved: read the inputs again
		case "up", "k":
			pe.move(-1)
		case "down", "j":
			pe.move(1)
		}
	case form.Text:
		in := pe.input(fl.ID)
		switch s {
		case "up":
			pe.move(-1)
		case "down", "enter":
			pe.move(1)
		default:
			in.key(m)
			pe.ed.Set(fl.ID, in.String())
		}
	case form.Area:
		pe.area.Focus() // keys can come before the next draw focuses it
		li := pe.area.LineInfo()
		switch {
		case s == "up" && pe.area.Line() == 0 && li.RowOffset == 0:
			pe.move(-1)
		case s == "down" && pe.area.Line() == pe.area.LineCount()-1 && li.RowOffset >= li.Height-1:
			pe.move(1)
		default:
			var cmd tea.Cmd
			pe.area, cmd = pe.area.Update(m)
			pe.ed.Set(fl.ID, pe.area.Value())
			return cmd
		}
	}
	return nil
}

func (a *App) projectPaste(text string) {
	pe := a.pe
	switch fl, ok := pe.field(pe.cur); {
	case ok && fl.Kind == form.Text:
		in := pe.input(fl.ID)
		in.insert(text)
		pe.ed.Set(fl.ID, in.String())
	case ok && fl.Kind == form.Area:
		pe.area.InsertString(text)
		pe.ed.Set(fl.ID, pe.area.Value())
	}
}

// projectSave checks the form, clones the remote repos whose folder is missing, then writes config.yaml.
func (a *App) projectSave() tea.Cmd {
	pe := a.pe
	if err := pe.f.Check(); err != nil {
		pe.err = err.Error()
		var p *form.Problem
		if errors.As(err, &p) {
			if _, ok := pe.field(p.Field); ok {
				pe.cur = p.Field
			}
		}
		return nil
	}
	if a.live == nil {
		a.mode, a.pe = mMain, nil
		return a.setToast("Demo: nothing is saved.")
	}
	_, p := pe.f.Build()
	pe.steps = nil
	for _, n := range p.RepoNames() {
		if clone, setup := a.repoSteps(n, p.Repos[n]); clone || setup {
			pe.steps = append(pe.steps, n)
		}
	}
	if _, err := exec.LookPath("wt"); err != nil && slices.ContainsFunc(pe.steps, func(n string) bool { return p.Repos[n].Layout == runner.LayoutBare }) {
		pe.steps, pe.err = nil, "the wt program is not on your PATH. Install worktrunk, or set Worktrunk to No."
		return nil
	}
	return a.projectNext()
}

// repoSteps says what a save does for one repo: clone it (a remote whose folder is missing or empty), and
// set up worktrunk (a worktrunk repo that is new in this project, or was just cloned).
func (a *App) repoSteps(name string, r config.Repo) (clone, setup bool) {
	old, _ := a.cfg().Project(a.pe.f.Old)
	_, known := old.Repos[name]
	clone = r.NeedsClone()
	return clone, r.Layout == runner.LayoutBare && (clone || !known)
}

// projectNext sets up the next repo in the user's terminal, so git, wt and claude can show their output
// and ask questions. When none is left it writes the project.
func (a *App) projectNext() tea.Cmd {
	pe := a.pe
	if len(pe.steps) == 0 {
		return a.projectWrite()
	}
	n := pe.steps[0]
	pe.steps = pe.steps[1:]
	_, p := pe.f.Build()
	r := p.Repos[n]
	clone, _ := a.repoSteps(n, r)
	claude := a.live.R.Claude.Path
	if claude == "" {
		claude = "claude"
	}
	return tea.ExecProcess(runner.SetupCommand(r.Remote, config.ExpandHome(r.Path), r.Layout, claude, clone),
		func(err error) tea.Msg { return cloneDoneMsg{n, err} })
}

func (a *App) projectCloned(m cloneDoneMsg) tea.Cmd {
	pe := a.pe
	if pe == nil {
		return nil
	}
	if m.err != nil {
		pe.steps, pe.err = nil, "setting up "+m.repo+" failed. Check the URL, your access and the output of git or wt, then save again."
		pe.cur = pe.f.RepoField(m.repo, "remote")
		return nil
	}
	return a.projectNext()
}

func (a *App) projectWrite() tea.Cmd {
	pe := a.pe
	name, p := pe.f.Build()
	name, err := config.SaveProject(pe.f.Old, name, p)
	if err == nil {
		err = a.reloadConfig()
	}
	if err != nil {
		pe.err = err.Error()
		return nil
	}
	if pe.f.Old != "" && a.projOpen == pe.f.Old {
		a.projOpen = name
	}
	if pe.f.Old != "" { // the tasks of the project follow a new project name and new repo names
		renames := pe.f.Renames()
		for _, t := range a.src {
			if t.Project != pe.f.Old {
				continue
			}
			changed := t.Project != name
			t.Project, t.Repos = name, slices.Clone(t.Repos)
			for i, r := range t.Repos {
				if n, ok := renames[r]; ok {
					t.Repos[i], changed = n, true
				}
			}
			if n, ok := renames[t.Lead]; ok {
				t.Lead, changed = n, true
			}
			if !changed {
				continue
			}
			if err := a.live.R.Store.Save(&t); err != nil {
				a.fail = "project saved, but " + t.ID + " still names the old project or repos: " + err.Error()
			}
		}
	}
	a.mode, a.pe = mMain, nil
	a.projCur = max(sort.SearchStrings(a.projectNames(), name), 0)
	return a.setToast("Saved project " + name)
}

// ---- drawing ----

func (a *App) projectEditView(h int) string {
	pe := a.pe
	lw := a.w
	wide := a.w >= 120
	if wide {
		lw = a.w - sideW
	}
	lines, focus := a.projectLines(lw - 4)
	label, hint := a.projectHelp()
	left := a.formBody(pe.title, lines, focus, label, hint, lw, h, wide)
	if !wide {
		return left
	}
	return ui.Beside(left, a.formSide(label, hint, a.projectEditSummary(sideW-5), h))
}

func (a *App) rule(name string, cw int) string {
	return a.p.Muted("── " + name + " " + strings.Repeat("─", max(cw-ansi.StringWidth(name)-4, 0)))
}

// hintColor colors a folder hint by its first symbol: ✓ ok, ✗ problem, ▲ warning.
func (a *App) hintColor(h string) color.Color {
	switch {
	case strings.HasPrefix(h, "✓"):
		return a.p.T.OK
	case strings.HasPrefix(h, "✗"):
		return a.p.T.Danger
	case strings.HasPrefix(h, "▲"):
		return a.p.T.Warn
	}
	return a.p.T.TextMuted
}

func (a *App) projectLines(cw int) (lines []string, focus int) {
	pe := a.pe
	f := pe.ed
	vw := cw - 1 - formLabelW - 1
	pad := strings.Repeat(" ", 1+formLabelW+1)
	for _, fl := range f.Fields() {
		var repo int
		switch {
		case pe.sections[fl.ID] != "":
			lines = a.section(lines, pe.sections[fl.ID], cw)
		case strings.HasSuffix(fl.ID, ".name"):
			fmt.Sscanf(fl.ID, "repo.%d.name", &repo)
			title := fmt.Sprintf("Repo %d", repo+1)
			if n := strings.TrimSpace(f.Val(fl.ID)); n != "" {
				title += " · " + n
			}
			lines = a.section(lines, title, cw)
		case fl.ID == "repo.add":
			lines = append(lines, "")
		}
		focused := pe.cur == fl.ID
		if focused {
			focus = len(lines)
		}
		mark, lab := " ", a.p.Muted(ui.Fit(fl.Label, formLabelW))
		if focused {
			mark, lab = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌"), a.p.Fg(a.p.T.BorderFocus).Bold(true).Render(ui.Fit(fl.Label, formLabelW))
		}
		switch fl.Kind {
		case form.Choice:
			i, _ := f.Selected(fl)
			lines = append(lines, mark+lab+" "+a.choiceLine(fl.Opts, i, vw, focused))
		case form.Text:
			lines = append(lines, mark+lab+" "+a.inputBox(pe.input(fl.ID), fl.Placeholder, vw, focused))
		case form.Area:
			if pe.areaW != vw-2 {
				pe.area.SetWidth(vw - 2)
				pe.area.SetHeight(4)
				pe.areaW = vw - 2
			}
			pe.area.Placeholder = fl.Placeholder
			if focused {
				pe.area.Focus()
			} else {
				pe.area.Blur()
			}
			gut := a.p.Fg(a.p.T.Border).Render("▎ ")
			if focused {
				gut = a.p.Fg(a.p.T.BorderFocus).Render("▎ ")
			}
			for n, l := range strings.Split(pe.area.View(), "\n") {
				if n == 0 {
					lines = append(lines, mark+lab+" "+gut+ui.Fit(l, vw-2))
				} else {
					lines = append(lines, pad+gut+ui.Fit(l, vw-2))
				}
			}
		case form.Action:
			button := a.p.Muted("[ " + fl.Label + " ]")
			if focused {
				button = a.p.Seg("[ "+fl.Label+" ]", a.p.T.BorderFocus, true, true)
			}
			lines = append(lines, mark+strings.Repeat(" ", formLabelW)+" "+button)
		}
	}
	lines = append(lines, "")
	button := func(id, label string) string {
		if pe.cur == id {
			focus = len(lines)
			return a.p.Seg("[ "+label+" ]", a.p.T.BorderFocus, true, true)
		}
		return a.p.Muted("[ " + label + " ]")
	}
	return append(lines, pad+button(idSave, "Save")+"  "+button(idCancel, "Cancel")), focus
}

// projectHelp is the name and the help text of the project or goal form row you are on.
func (a *App) projectHelp() (label, hint string) {
	pe := a.pe
	switch pe.cur {
	case idSave:
		return "Save", "Saves the " + pe.noun + ". The summary below says if a value is still needed."
	case idCancel:
		return "Cancel", "Closes the form. What you typed is not saved."
	}
	fl, ok := pe.field(pe.cur)
	if !ok {
		return "", ""
	}
	return fl.Label, pe.ed.HintFor(fl)
}

func (a *App) projectEditSummary(w int) []string {
	f := a.pe.ed
	var out []string
	for _, s := range f.Summary() {
		for _, l := range wrapLines(s, w) {
			out = append(out, a.p.Plain(l))
		}
	}
	out = append(out, "")
	if err := f.Check(); err != nil {
		for _, l := range wrapLines("Still needed: "+err.Error()+".", w) {
			out = append(out, a.p.Fg(a.p.T.Warn).Render(l))
		}
		return out
	}
	return append(out, a.p.Fg(a.p.T.OK).Render("✓ Ready to save."))
}

// projectFooter is the key line of the project form.
func (a *App) projectFooter() []string {
	k := a.keyHint
	pe := a.pe
	parts := []string{k("tab", "next field")}
	switch fl, _ := pe.field(pe.cur); {
	case pe.cur == idSave || pe.cur == idCancel:
		parts = []string{k("←→", "choose"), k("enter", "select")}
	case fl.Kind == form.Choice:
		parts = append(parts, k("←→", "change"))
	case fl.Kind == form.Action:
		parts = append(parts, k("enter", "do it"))
	default:
		parts = append(parts, k("enter", "next"))
	}
	if pe.cur == pe.ids()[0] { // the short way to Save and Cancel
		parts = append(parts, k("shift+tab", "buttons"))
	}
	return append(parts, k("esc", "cancel"))
}

// reloadConfig reads config.yaml again, so the form and the runner see the new projects.
func (a *App) reloadConfig() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	a.live.R.Cfg, a.repoInfo = cfg, nil
	return nil
}

// deleteProject removes a project from config.yaml.
func (a *App) deleteProject(name string) tea.Cmd {
	if a.live == nil {
		return a.setToast("Demo: nothing is deleted.")
	}
	err := config.DeleteProject(name)
	if err == nil {
		err = a.reloadConfig()
	}
	if err != nil {
		return a.setToast(err.Error())
	}
	a.projCur = clamp(a.projCur, len(a.projectNames()))
	return a.setToast("Deleted project " + name)
}
