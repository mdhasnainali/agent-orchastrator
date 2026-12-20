package tui

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/task"
	"orch/internal/tui/ui"
)

const (
	idSave     = "@save"
	idCancel   = "@cancel"
	formLabelW = 14
	sideW      = 42
)

// lineInput is a one-line text editor: the value is a rune slice and a cursor.
type lineInput struct {
	r   []rune
	pos int
}

func newLine(s string) *lineInput { l := &lineInput{}; l.set(s); return l }

func (l *lineInput) set(s string)   { l.r = []rune(s); l.pos = len(l.r) }
func (l *lineInput) String() string { return string(l.r) }
func (l *lineInput) insert(s string) {
	in := []rune(strings.NewReplacer("\r", "", "\n", " ", "\t", " ").Replace(s))
	l.r = append(l.r[:l.pos], append(in, l.r[l.pos:]...)...)
	l.pos += len(in)
}

// key edits the text. It returns false for keys it does not use.
func (l *lineInput) key(m tea.KeyPressMsg) bool {
	switch s := m.String(); s {
	case "left":
		l.pos = max(l.pos-1, 0)
	case "right":
		l.pos = min(l.pos+1, len(l.r))
	case "home", "ctrl+a":
		l.pos = 0
	case "end", "ctrl+e":
		l.pos = len(l.r)
	case "backspace", "ctrl+h":
		if l.pos > 0 {
			l.r = append(l.r[:l.pos-1], l.r[l.pos:]...)
			l.pos--
		}
	case "delete", "ctrl+d":
		if l.pos < len(l.r) {
			l.r = append(l.r[:l.pos], l.r[l.pos+1:]...)
		}
	case "ctrl+u":
		l.r, l.pos = l.r[l.pos:], 0
	case "ctrl+k":
		l.r = l.r[:l.pos]
	case "ctrl+w":
		i := l.pos
		for i > 0 && l.r[i-1] == ' ' {
			i--
		}
		for i > 0 && l.r[i-1] != ' ' {
			i--
		}
		l.r = append(l.r[:i], l.r[l.pos:]...)
		l.pos = i
	default:
		if t := typed(m); t != "" {
			l.insert(t)
			return true
		}
		return false
	}
	return true
}

// formUI is the state of the task form on screen.
type formUI struct {
	f      *form.Form
	edit   bool
	cur    string // a field id, or idSave / idCancel
	sub    int    // the option under the cursor in a Multi field
	inputs map[string]*lineInput
	area   textarea.Model
	areaW  int
	areaH  int
	armed  bool   // esc was pressed once with unsaved changes
	err    string // the problem found by the last Save
	asking bool   // waiting for Claude to improve the prompt

	original, improved string // the prompt before and after Improve
	showingImproved    bool
}

type editedMsg struct {
	text string
	err  error
}
type improvedMsg struct {
	text string
	err  error
	form *formUI // the form that asked; an answer for a form that is closed is dropped
}

func (a *App) cfg() config.Config {
	if a.live != nil {
		return a.live.R.Cfg
	}
	return demoConfig()
}

func demoConfig() config.Config {
	return config.Config{
		Models: []string{"fable", "opus", "sonnet", "haiku", "claude-fable-5-2", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"},
		Projects: map[string]config.Project{
			"previa-api": {Path: "~/work/previa-api", Model: "claude-sonnet-5-5", Effort: "high", Permission: "acceptEdits"},
			"infra":      {Path: "~/work/infra", Model: "claude-sonnet-5-5", Effort: "medium", Permission: "acceptEdits"},
			"vault":      {Path: "~/notes", Model: "claude-haiku-5-5", Effort: "low", Permission: "dontAsk"},
			"abc": {Repos: map[string]config.Repo{"be": {Path: "~/work/abc/be"}, "fe": {Path: "~/work/abc/fe", Prefix: "fe"}},
				Model: "claude-sonnet-5-5", Effort: "high", Permission: "acceptEdits"},
		},
	}
}

func demoToTask(t Task) task.Task {
	return task.Task{ID: t.ID, Title: t.Title, Prompt: t.Prompt, Project: t.Project, Model: t.Model, Effort: t.Effort,
		Permission: t.Access, Isolate: true, Enabled: true, Start: "new", Created: "2026-12-01"}
}

func newArea(a *App) textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers, ta.Prompt, ta.CharLimit = false, "", 0
	ta.SetVirtualCursor(true)
	ta.KeyMap.LineEnd = key.NewBinding(key.WithKeys("end")) // ctrl+e opens the editor instead
	st := ta.Styles()
	text, hint := a.p.Fg(a.p.T.Text), a.p.Fg(a.p.T.TextMuted)
	for _, s := range []*textarea.StyleState{&st.Focused, &st.Blurred} {
		s.Base, s.Text, s.CursorLine, s.EndOfBuffer = a.p.Fg(nil), text, text, a.p.Fg(nil)
		s.Placeholder, s.Prompt = hint, a.p.Fg(nil)
	}
	st.Cursor.Color, st.Cursor.Blink = a.p.T.BorderFocus, false
	ta.SetStyles(st)
	return ta
}

// askTemplate asks before the chosen template replaces the prompt you wrote. No goes back to template was.
func (a *App) askTemplate(fs *formUI, was string) tea.Cmd {
	name := fs.f.Vals["template"]
	if name == "" {
		name = "Blank"
	}
	a.overlay, a.yes = oConfirm, false
	a.ask = &confirm{"Replace the prompt", []string{
		a.p.Strong("Replace your prompt with " + name + "?"),
		a.p.Plain("The text you wrote in Prompt is lost."),
		a.p.Plain("No keeps your text and the old choice.")}, "Yes, replace it", func() tea.Cmd {
		fs.f.LoadTemplate()
		fs.area.SetValue(fs.f.Vals["prompt"])
		return nil
	}, func() { fs.f.Vals["template"] = was }}
	return nil
}

// openTaskForm shows the form for a new task (edit false) or for an existing one.
func (a *App) openTaskForm(t task.Task, edit bool) tea.Cmd {
	cfg := a.cfg()
	names := config.Templates()
	text := func(n string) string { s, _ := config.Template(n); return s }
	if a.live == nil {
		names, text = []string{"morning-brief", "weekly-review"}, func(n string) string { return config.DefaultTemplates[n] }
	}
	f := form.New(cfg, t, names)
	f.TemplateText = text
	fs := &formUI{f: f, edit: edit, inputs: map[string]*lineInput{}, area: newArea(a)}
	fs.area.SetValue(f.Vals["prompt"])
	a.formFrom = mMain
	if a.mode == mDetail { // opened from a task page: go back to it
		a.formFrom = mDetail
	}
	a.fs, a.mode = fs, mForm
	a.setCur("title")
	return nil
}

func (a *App) closeForm() tea.Cmd {
	a.fs, a.mode = nil, a.formFrom
	if a.live != nil && a.live.Only {
		a.quit = true
	}
	return nil
}

func (fs *formUI) ids() []string {
	var out []string
	for _, f := range fs.f.Fields() {
		out = append(out, f.ID)
	}
	return append(out, idSave, idCancel)
}

func (fs *formUI) field(id string) (form.Field, bool) {
	for _, f := range fs.f.Fields() {
		if f.ID == id {
			return f, true
		}
	}
	return form.Field{}, false
}

func (fs *formUI) input(id string) *lineInput {
	if fs.inputs[id] == nil {
		fs.inputs[id] = newLine(fs.f.Vals[id])
	}
	return fs.inputs[id]
}

func (a *App) setCur(id string) {
	fs := a.fs
	fs.cur, fs.sub = id, 0
	if id == "prompt" {
		fs.area.Focus()
	} else {
		fs.area.Blur()
	}
}

func (a *App) moveCur(d int) {
	ids := a.fs.ids()
	i := 0
	for n, id := range ids {
		if id == a.fs.cur {
			i = n
		}
	}
	a.setCur(ids[(i+d+len(ids))%len(ids)])
}

// formKey handles a key press while the form is open.
func (a *App) formKey(m tea.KeyPressMsg) tea.Cmd {
	fs := a.fs
	s := m.String()
	fs.err = ""
	if fs.armed {
		if s == "esc" || s == "ctrl+c" {
			return a.closeForm()
		}
		fs.armed = false
	}
	switch s {
	case "esc", "ctrl+c":
		if fs.f.Dirty() {
			fs.armed = true
			return nil
		}
		return a.closeForm()
	case "tab":
		a.moveCur(1)
		return nil
	case "shift+tab":
		a.moveCur(-1)
		return nil
	case "ctrl+e":
		return a.editPrompt()
	case "ctrl+o":
		return a.improvePrompt()
	}
	switch fs.cur {
	case idSave:
		return a.buttonKey(s, true)
	case idCancel:
		return a.buttonKey(s, false)
	}
	fl, ok := fs.field(fs.cur)
	if !ok {
		a.setCur("title")
		return nil
	}
	switch fl.Kind {
	case form.Choice:
		was, yours := fs.f.Vals["template"], fl.ID == "template" && fs.f.Yours(fs.f.Vals["template"])
		switch s {
		case "left", "h":
			fs.f.Step(fl, -1)
		case "right", "l", "space", " ":
			fs.f.Step(fl, 1)
		case "up", "k":
			a.moveCur(-1)
		case "down", "j", "enter":
			a.moveCur(1)
		}
		if fl.ID == "template" && yours && fs.f.Vals["template"] != was {
			return a.askTemplate(fs, was)
		}
		if fl.ID == "template" {
			fs.area.SetValue(fs.f.Vals["prompt"])
		}
	case form.Multi:
		switch s {
		case "left", "h":
			fs.sub = max(fs.sub-1, 0)
		case "right", "l":
			fs.sub = min(fs.sub+1, len(fl.Opts)-1)
		case "space", " ", "x":
			fs.f.Toggle(fl, fs.sub)
		case "up", "k":
			a.moveCur(-1)
		case "down", "j", "enter":
			a.moveCur(1)
		}
	case form.Text:
		in := fs.input(fl.ID)
		switch s {
		case "up":
			a.moveCur(-1)
		case "down", "enter":
			a.moveCur(1)
		default:
			in.key(m)
			fs.f.Set(fl.ID, in.String())
		}
	case form.Area:
		li := fs.area.LineInfo()
		switch {
		case s == "up" && fs.area.Line() == 0 && li.RowOffset == 0:
			a.moveCur(-1)
		case s == "down" && fs.area.Line() == fs.area.LineCount()-1 && li.RowOffset >= li.Height-1:
			a.moveCur(1)
		default:
			var cmd tea.Cmd
			fs.area, cmd = fs.area.Update(m)
			fs.f.Set("prompt", fs.area.Value())
			return cmd
		}
	}
	return nil
}

func (a *App) buttonKey(s string, save bool) tea.Cmd {
	switch s {
	case "left", "right", "h", "l":
		a.setCur(map[bool]string{true: idCancel, false: idSave}[save])
	case "up", "k":
		a.moveCur(-1)
	case "enter", "space", " ":
		if save {
			return a.formSave()
		}
		return a.closeForm()
	}
	return nil
}

func (a *App) formPaste(text string) {
	fs := a.fs
	switch fl, _ := fs.field(fs.cur); fl.Kind {
	case form.Text:
		in := fs.input(fl.ID)
		in.insert(text)
		fs.f.Set(fl.ID, in.String())
	case form.Area:
		fs.area.InsertString(text)
		fs.f.Set("prompt", fs.area.Value())
	}
}

func (a *App) formSave() tea.Cmd {
	fs := a.fs
	if _, err := fs.f.Check(); err != nil {
		fs.err = err.Error()
		var p *form.Problem
		if errors.As(err, &p) {
			if _, ok := fs.field(p.Field); ok {
				a.setCur(p.Field)
			}
		}
		return nil
	}
	t, runNow := fs.f.Build(), fs.f.RunNow()
	a.fs, a.mode = nil, a.formFrom
	if a.live == nil {
		return a.setToast("Demo: saved “" + t.Title + "”. Nothing was written.")
	}
	R := a.live.R
	return func() tea.Msg {
		if err := R.Store.Save(&t); err != nil {
			return actionMsg{err: err, form: fs} // nothing was written: the form opens again
		}
		if !runNow {
			return actionMsg{toast: "Saved " + t.ID + " · " + t.Title}
		}
		run, err := R.Run(t, "manual")
		return actionMsg{toast: fmt.Sprintf("Saved %s and started run %d", t.ID, run.Run), err: err}
	}
}

// editPrompt opens the prompt in your editor and reads it back.
func (a *App) editPrompt() tea.Cmd {
	fs := a.fs
	if fs.cur != "prompt" {
		return nil
	}
	file, err := os.CreateTemp("", "orch-prompt-*.md")
	if err != nil {
		fs.err = err.Error()
		return nil
	}
	file.WriteString(fs.f.Vals["prompt"])
	file.Close()
	return tea.ExecProcess(a.editorCommand(file.Name()), func(err error) tea.Msg {
		data, _ := os.ReadFile(file.Name())
		os.Remove(file.Name())
		return editedMsg{string(data), err}
	})
}

// editorCommand opens file in the editor from config.yaml, else $VISUAL, $EDITOR or vi.
func (a *App) editorCommand(file string) *exec.Cmd {
	editor := a.cfg().Editor
	for _, e := range []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi"} {
		if editor == "" {
			editor = e
		}
	}
	parts := strings.Fields(editor)
	if len(parts) == 0 {
		parts = []string{"vi"}
	}
	return exec.Command(parts[0], append(parts[1:], file)...)
}

// improvePrompt asks Claude for a better prompt. A second press switches back to your own text.
func (a *App) improvePrompt() tea.Cmd {
	fs := a.fs
	switch {
	case a.live == nil:
		return a.setToast("Improve asks Claude, so it only works in the real app.")
	case fs.asking:
		return nil
	case fs.improved != "":
		if fs.showingImproved { // each side keeps the edits you made to it
			fs.improved = fs.area.Value()
			fs.area.SetValue(fs.original)
		} else {
			fs.original = fs.area.Value()
			fs.area.SetValue(fs.improved)
		}
		fs.showingImproved = !fs.showingImproved
		fs.f.Set("prompt", fs.area.Value())
		return nil
	case strings.TrimSpace(fs.f.Vals["prompt"]) == "":
		fs.err = "write a prompt first"
		return nil
	}
	fs.asking = true
	R, draft := a.live.R, fs.f.Vals["prompt"]
	return func() tea.Msg {
		out, err := R.Claude.Optimize(R.Cfg.OptimizerModel, draft)
		return improvedMsg{out, err, fs}
	}
}

// formMsg handles the messages that come back to an open form.
func (a *App) formMsg(msg tea.Msg) {
	fs := a.fs
	if fs == nil {
		return
	}
	switch m := msg.(type) {
	case editedMsg:
		if m.err != nil {
			fs.err = "editor: " + m.err.Error()
			return
		}
		fs.area.SetValue(strings.TrimRight(m.text, "\n"))
		fs.f.Set("prompt", fs.area.Value())
		fs.improved, fs.showingImproved = "", false
	case improvedMsg:
		if m.form != fs {
			return
		}
		fs.asking = false
		if m.err != nil {
			fs.err = "could not improve the prompt (your text is kept): " + m.err.Error()
			return
		}
		fs.original, fs.improved, fs.showingImproved = fs.f.Vals["prompt"], strings.TrimSpace(m.text), true
		fs.area.SetValue(fs.improved)
		fs.f.Set("prompt", fs.improved)
	}
}

// ---- drawing ----

func (a *App) radio(on bool) string {
	switch {
	case a.p.ASCII && on:
		return "(*)"
	case a.p.ASCII:
		return "( )"
	case on:
		return "●"
	}
	return "○"
}

// choiceLine shows every option when they fit, and one option with arrows when they do not.
func (a *App) choiceLine(opts []form.Opt, sel, w int, focused bool) string {
	total := 0
	for _, o := range opts {
		total += 2 + ansi.StringWidth(o.Label) + 2
	}
	if total-2 > w {
		o := opts[sel]
		return a.p.Fg(a.p.T.BorderFocus).Bold(focused).Render("‹ "+o.Label+" ›") + a.p.Muted(fmt.Sprintf("  %d of %d", sel+1, len(opts)))
	}
	var parts []string
	for i, o := range opts {
		switch {
		case i == sel && focused:
			parts = append(parts, a.p.Fg(a.p.T.BorderFocus).Bold(true).Render(a.radio(true)+" "+o.Label))
		case i == sel:
			parts = append(parts, a.p.Fg(a.p.T.TextStrong).Bold(true).Render(a.radio(true)+" "+o.Label))
		default:
			parts = append(parts, a.p.Muted(a.radio(false)+" "+o.Label))
		}
	}
	return strings.Join(parts, "  ")
}

// multiLines draws the options of a Multi field as check boxes, wrapped to w cells.
func (a *App) multiLines(fl form.Field, w int, focused bool) []string {
	on := a.fs.f.Ticked(fl.ID)
	var lines []string
	cur, used := "", 0
	for i, o := range fl.Opts {
		box := "[ ]"
		if on[o.Value] {
			box = a.sym("[✓]", "[x]")
		}
		text := box + " " + o.Label
		item := a.p.Muted(text)
		switch {
		case focused && i == a.fs.sub:
			item = a.p.Seg(text, a.p.T.BorderFocus, true, true)
		case on[o.Value]:
			item = a.p.Fg(a.p.T.TextStrong).Bold(true).Render(text)
		}
		if width := ansi.StringWidth(text); used > 0 && used+2+width > w {
			lines, cur, used = append(lines, cur), "", 0
		}
		if used > 0 {
			cur += "  "
			used += 2
		}
		cur += item
		used += ansi.StringWidth(text)
	}
	return append(lines, cur)
}

// inputBox draws a one-line field as a filled box (or [ brackets ] without color).
func (a *App) inputBox(in *lineInput, ph string, w int, focused bool) string {
	inner := w
	var bg color.Color // a field you are not on is plain text, like a choice row: stacked fields never merge
	if focused {
		bg = a.p.T.Selection
	}
	if a.p.T.NoColor {
		inner -= 2
	}
	room := max(inner-2, 1)
	off := max(in.pos-room+1, 0)
	vis := in.r[min(off, len(in.r)):min(off+room, len(in.r))]
	var segs []seg
	segs = append(segs, seg{t: " "})
	switch {
	case len(in.r) == 0 && !focused:
		segs = append(segs, seg{ph, a.p.T.TextMuted, false})
	default:
		at := in.pos - off
		before, rest := string(vis[:min(at, len(vis))]), ""
		cursor := " "
		if at < len(vis) {
			cursor, rest = string(vis[at]), string(vis[at+1:])
		}
		segs = append(segs, seg{before, a.p.T.TextStrong, false})
		if focused {
			segs = append(segs, seg{a.p.Fg(a.p.T.BorderFocus).Reverse(true).Render(cursor), nil, false})
		} else if cursor != " " {
			segs = append(segs, seg{cursor, a.p.T.TextStrong, false})
		}
		segs = append(segs, seg{rest, a.p.T.TextStrong, false})
		if len(in.r) == 0 && focused {
			segs = append(segs, seg{ph, a.p.T.TextMuted, false})
		}
	}
	box := a.tile(segs, inner, bg)
	if a.p.T.NoColor {
		return "[" + box + "]"
	}
	return box
}

func (a *App) formLines(cw, room int) (lines []string, focus int) {
	fs := a.fs
	f := fs.f
	vw := cw - 1 - formLabelW - 1
	pad := strings.Repeat(" ", 1+formLabelW+1)
	section := func(name string) { lines = a.section(lines, name, cw) }
	for _, fl := range f.Fields() {
		if fl.ID == "project" {
			section("How it runs")
		}
		if fl.ID == "when" {
			section("When")
		}
		focused := fs.cur == fl.ID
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
		case form.Multi:
			for n, l := range a.multiLines(fl, vw, focused) {
				if n == 0 {
					lines = append(lines, mark+lab+" "+l)
				} else {
					lines = append(lines, pad+l)
				}
			}
		case form.Text:
			lines = append(lines, mark+lab+" "+a.inputBox(fs.input(fl.ID), fl.Placeholder, vw, focused))
		case form.Area:
			ah := 5
			switch {
			case room < 20:
				ah = 3
			case room >= 30:
				ah = 8
			}
			if fs.areaW != vw-2 || fs.areaH != ah {
				fs.area.SetWidth(vw - 2)
				fs.area.SetHeight(ah)
				fs.areaW, fs.areaH = vw-2, ah
			}
			fs.area.Placeholder = fl.Placeholder
			gut := a.p.Fg(a.p.T.Border).Render("▎ ")
			if focused {
				gut = a.p.Fg(a.p.T.BorderFocus).Render("▎ ")
			}
			for n, l := range strings.Split(fs.area.View(), "\n") {
				if n == 0 {
					lines = append(lines, mark+lab+" "+gut+ui.Fit(l, vw-2))
				} else {
					lines = append(lines, pad+gut+ui.Fit(l, vw-2))
				}
			}
			switch {
			case fs.asking:
				lines = append(lines, pad+a.p.Fg(a.p.T.Working).Render("Asking Claude to improve the prompt…"))
			case fs.improved != "" && fs.showingImproved:
				lines = append(lines, pad+a.p.Fg(a.p.T.OK).Render("✓ Improved by Claude.")+a.p.Muted(" ctrl+o brings back your text."))
			case fs.improved != "":
				lines = append(lines, pad+a.p.Muted("Your own text. ctrl+o shows Claude's version again."))
			}
		}
	}
	lines = append(lines, "")
	save := "Save"
	if f.RunNow() {
		save = "Save and run"
	}
	button := func(id, label string) string {
		if fs.cur == id {
			focus = len(lines)
			return a.p.Seg("[ "+label+" ]", a.p.T.BorderFocus, true, true)
		}
		return a.p.Muted("[ " + label + " ]")
	}
	lines = append(lines, pad+button(idSave, save)+"  "+button(idCancel, "Cancel"))
	return lines, focus
}

func wrapLines(s string, w int) []string { return strings.Split(ansi.Wrap(s, max(w, 8), ""), "\n") }

func (a *App) summaryLines(w int) []string {
	f := a.fs.f
	var out []string
	for _, s := range f.Summary(a.clock()) {
		for _, l := range wrapLines(s, w) {
			out = append(out, a.p.Plain(l))
		}
	}
	out = append(out, "")
	hint, err := f.Check()
	switch {
	case err != nil:
		for _, l := range wrapLines("Still needed: "+err.Error()+".", w) {
			out = append(out, a.p.Fg(a.p.T.Warn).Render(l))
		}
	case hint != "":
		for _, l := range wrapLines(hint, w) {
			out = append(out, a.p.Fg(a.p.T.Warn).Render(l))
		}
	default:
		out = append(out, a.p.Fg(a.p.T.OK).Render("✓ Ready to save."))
	}
	out = append(out, "", a.p.Strong("Command"))
	for _, l := range strings.Split(f.Preview(), "\n") {
		for _, w := range wrapLines(l, w) {
			out = append(out, a.p.Muted(w))
		}
	}
	return out
}

func (a *App) formView(h int) string {
	fs := a.fs
	if fs == nil {
		return ""
	}
	wide := a.w >= 120
	lw := a.w
	if wide {
		lw = a.w - sideW
	}
	lines, focus := a.formLines(lw-4, h-2)
	title := "New task"
	if fs.edit {
		title = "Edit " + fs.f.In.ID + " · " + fs.f.In.Title
	}
	label, hint := a.formHelp()
	left := a.formBody(title, lines, focus, label, hint, lw, h, wide)
	if !wide {
		return left
	}
	return ui.Beside(left, a.formSide(label, hint, a.summaryLines(sideW-5), h))
}

// formHelp is the name and the help text of the task form row you are on.
func (a *App) formHelp() (label, hint string) {
	fs := a.fs
	switch fs.cur {
	case idSave:
		return "Save", "Saves the task. The summary below says if a value is still needed."
	case idCancel:
		return "Cancel", "Closes the form. What you typed is not saved."
	}
	fl, ok := fs.field(fs.cur)
	if !ok {
		return "", ""
	}
	hint = fs.f.HintFor(fl)
	if fl.Kind == form.Multi {
		hint = strings.TrimSpace(fl.Opts[min(fs.sub, len(fl.Opts)-1)].Hint + " " + hint)
	}
	return fl.Label, hint
}

// helpH is the height of the help panel beside a form. It never changes, so nothing moves with the cursor.
const helpH = 8

// formSide is the right column of a wide form: the help of the row you are on, then the summary.
func (a *App) formSide(label, hint string, summary []string, h int) string {
	help := a.p.Panel(helpTitle(label), a.helpLines(hint, sideW-5, helpH-2), sideW-1, helpH, false)
	return help + "\n" + a.p.Panel("Summary", summary, sideW-1, h-helpH, false)
}

// formBody is the left panel of a form. With no room for the side column, the help sits in a strip of
// fixed height at its bottom.
func (a *App) formBody(title string, lines []string, focus int, label, hint string, w, h int, wide bool) string {
	if wide {
		return a.p.Panel(title, window(lines, focus, h-2), w, h, true)
	}
	n := 2
	if h >= 24 {
		n = 3
	}
	rows := max(h-2-n-1, 1)
	body := window(lines, focus, rows)
	for len(body) < rows {
		body = append(body, "")
	}
	help := a.helpLines(hint, w-4, n)
	for len(help) < n {
		help = append(help, "")
	}
	return a.p.Panel(title, append(append(body, a.rule(helpTitle(label), w-4)), help...), w, h, true)
}

// helpLines is hint wrapped to w, at most n lines, in the color its first symbol asks for.
func (a *App) helpLines(hint string, w, n int) []string {
	var out []string
	for _, l := range wrapLines(hint, w) {
		if l != "" {
			out = append(out, a.p.Fg(a.hintColor(hint)).Render(l))
		}
	}
	if len(out) > n { // shortcut: a longer hint is cut with …; hints are 1 to 4 lines today
		out = out[:n]
		out[n-1] = ui.Fit(out[n-1], w-1) + "…"
	}
	return out
}

func helpTitle(label string) string {
	if label == "" {
		return "Help"
	}
	return "Help · " + label
}

// formFooter is the key line while the form is open.
func (a *App) formFooter() []string {
	k := a.keyHint
	fs := a.fs
	parts := []string{k("tab", "next field")}
	switch fl, _ := fs.field(fs.cur); {
	case fs.cur == idSave || fs.cur == idCancel:
		parts = []string{k("←→", "choose"), k("enter", "select")}
	case fl.Kind == form.Choice:
		parts = append(parts, k("←→", "change"))
	case fl.Kind == form.Multi:
		parts = append(parts, k("←→", "move"), k("space", "tick"))
	case fl.Kind == form.Area:
		parts = append(parts, k("ctrl+e", "editor"), k("ctrl+o", "improve"))
	default:
		parts = append(parts, k("enter", "next"))
	}
	if fs.cur == fs.ids()[0] { // the short way to Save and Cancel
		parts = append(parts, k("shift+tab", "buttons"))
	}
	return append(parts, k("esc", "cancel"))
}
