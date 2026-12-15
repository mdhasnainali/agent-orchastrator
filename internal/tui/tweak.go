package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/form"
	"orch/internal/runner"
	"orch/internal/tui/ui"
)

// The ways a tweak can treat one session. The order is the order on screen.
var tweakWays = []form.Opt{
	{Label: "Continue", Value: "continue", Hint: "The same session goes on. It keeps all it knows, and its context keeps growing."},
	{Label: "New", Value: "new", Hint: "A fresh session with an empty context in the same folder. It is told the task and that earlier work is in the folder."},
	{Label: "Skip", Value: "skip", Hint: "This session gets nothing and does not run. The others cannot talk to it."},
}

const wayContinue, waySkip = 0, 2

// tweakRow is one session the tweak can go to: the newest session of each repo of the task.
type tweakRow struct {
	s   int // the session, an index into the task's sessions
	way int // an index into tweakWays
}

// tweakUI is the tweak box. Focus moves over the rows, the "Prompt to" choice, the prompt, then Send and Cancel.
type tweakUI struct {
	t     int
	rows  []tweakRow
	lead  int // the row that gets the prompt; the other picked rows wait for its message
	cur   int // a row index, or len(rows) + one of tfLead … tfCancel
	area  textarea.Model
	from  mode // where the box goes back to
	armed bool // esc was pressed once with text in the box
	err   string
}

const (
	tfLead = iota // only with two rows or more
	tfPrompt
	tfSend
	tfCancel
	tfCount
)

func (tw *tweakUI) at(f int) bool { return tw.cur == len(tw.rows)+f }

func (tw *tweakUI) set(cur int) {
	tw.cur = cur
	if tw.at(tfPrompt) {
		tw.area.Focus()
	} else {
		tw.area.Blur()
	}
}

// move steps the focus by d, past the "Prompt to" choice when there is only one row.
func (tw *tweakUI) move(d int) {
	n := len(tw.rows) + tfCount
	cur := (tw.cur + d + n) % n
	if len(tw.rows) < 2 && cur == len(tw.rows)+tfLead {
		cur = (cur + d + n) % n
	}
	tw.set(cur)
}

func isLive(s Sess) bool { return s.State == ui.Working || s.State == ui.Needs }

// openTweak opens the tweak box for task t. It lists the newest session of each repo; session s stands for its repo.
func (a *App) openTweak(t, s int) tea.Cmd {
	tk := a.tasks[t]
	if len(tk.Sessions) == 0 {
		return a.setToast("Run " + tk.ID + " first. A tweak goes on from an earlier run.")
	}
	tw := &tweakUI{t: t, area: newArea(a), from: a.mode}
	seen := map[string]bool{}
	for i, x := range tk.Sessions {
		if seen[x.Repo] || (a.live != nil && x.Session == "") {
			continue
		}
		seen[x.Repo] = true
		if x.Repo == tk.Sessions[s].Repo {
			i = s
		}
		way := wayContinue
		if isLive(tk.Sessions[i]) {
			way = waySkip // a busy session cannot continue; you pick
		}
		tw.rows = append(tw.rows, tweakRow{s: i, way: way})
	}
	if len(tw.rows) == 0 {
		return a.setToast("The runs of " + tk.ID + " have no session to go on from.")
	}
	// The task's lead repo gets the prompt, unless it is busy.
	slices.SortStableFunc(tw.rows, func(x, y tweakRow) int {
		return repoRank(tk, tk.Sessions[x.s].Repo) - repoRank(tk, tk.Sessions[y.s].Repo)
	})
	for i, r := range tw.rows {
		if r.way != waySkip {
			tw.lead = i
			break
		}
	}
	tw.area.Placeholder = "What should change? For example: show the error under the field, not in a popup."
	tw.set(len(tw.rows) + tfPrompt)
	a.tw, a.mode = tw, mTweak
	return nil
}

// repoRank is the place of a repo in the task's order, lead first; a repo the task no longer has goes last.
func repoRank(t Task, repo string) int {
	if i := slices.Index(t.Lead, repo); i >= 0 {
		return i
	}
	return len(t.Lead)
}

func (a *App) closeTweak() {
	a.mode, a.tw = a.tw.from, nil
}

func (a *App) tweakKey(m tea.KeyPressMsg) tea.Cmd {
	tw := a.tw
	tw.err = ""
	s := m.String()
	if tw.armed {
		if s == "esc" || s == "ctrl+c" {
			a.closeTweak()
			return nil
		}
		tw.armed = false
	}
	switch s {
	case "esc", "ctrl+c":
		if strings.TrimSpace(tw.area.Value()) != "" {
			tw.armed, tw.err = true, "Discard this prompt? Press esc again to discard it, or any other key to keep writing."
			return nil
		}
		a.closeTweak()
		return nil
	case "tab":
		tw.move(1)
		return nil
	case "shift+tab":
		tw.move(-1)
		return nil
	}
	switch {
	case tw.cur < len(tw.rows) || tw.at(tfLead):
		pick := func(d int) {
			if tw.at(tfLead) {
				tw.lead = max(min(tw.lead+d, len(tw.rows)-1), 0)
				return
			}
			r := &tw.rows[tw.cur]
			r.way = max(min(r.way+d, len(tweakWays)-1), 0)
		}
		switch s {
		case "left", "h":
			pick(-1)
		case "right", "l", "space", " ":
			pick(1)
		case "up", "k":
			tw.move(-1)
		case "down", "j", "enter":
			tw.move(1)
		}
	case tw.at(tfPrompt):
		li := tw.area.LineInfo()
		switch {
		case s == "up" && tw.area.Line() == 0 && li.RowOffset == 0:
			tw.move(-1)
		case s == "down" && tw.area.Line() == tw.area.LineCount()-1 && li.RowOffset >= li.Height-1:
			tw.move(1)
		default:
			var cmd tea.Cmd
			tw.area, cmd = tw.area.Update(m)
			return cmd
		}
	default: // the Send and Cancel buttons
		switch s {
		case "left", "right", "h", "l":
			tw.set(len(tw.rows) + map[bool]int{true: tfCancel, false: tfSend}[tw.at(tfSend)])
		case "up", "k":
			tw.move(-1)
		case "enter", "space", " ":
			if tw.at(tfSend) {
				return a.sendTweak()
			}
			a.closeTweak()
		}
	}
	return nil
}

// tweakPlan is what Send would do: the row that gets the prompt first, then the other picked rows.
func (tw *tweakUI) plan() []tweakRow {
	var out []tweakRow
	for i, r := range tw.rows {
		if r.way == waySkip {
			continue
		}
		if i == tw.lead {
			out = append([]tweakRow{r}, out...)
		} else {
			out = append(out, r)
		}
	}
	return out
}

// planText says in words what Send does: "be (continue) gets the prompt; fe (new) waits for its message".
func planText(t Task, plan []tweakRow) string {
	word := func(r tweakRow) string { return repoName(t.Sessions[r.s]) + " (" + tweakWays[r.way].Value + ")" }
	text := word(plan[0]) + " gets the prompt"
	if len(plan) > 1 {
		var rest []string
		for _, r := range plan[1:] {
			rest = append(rest, word(r))
		}
		text += "; " + strings.Join(rest, ", ") + " waits for its message"
	}
	return text
}

// sendTweak checks the box, then starts the run. A problem keeps the box open, so the text is not lost.
// shortcut: an error from starting the sessions closes the box and loses the text; keep a draft if that happens often.
func (a *App) sendTweak() tea.Cmd {
	tw := a.tw
	tk := a.tasks[tw.t]
	text := strings.TrimSpace(tw.area.Value())
	plan := tw.plan()
	lead := tw.rows[tw.lead]
	switch {
	case text == "":
		tw.err = "Write the new prompt first."
		tw.set(len(tw.rows) + tfPrompt)
		return nil
	case len(plan) == 0:
		tw.err = "Every session says Skip. Pick Continue or New for at least one."
		tw.set(0)
		return nil
	case lead.way == waySkip:
		name := repoName(tk.Sessions[lead.s])
		tw.err = "The prompt goes to " + name + ", but " + name + " is on Skip. Pick Continue or New for it, or send the prompt to another session."
		tw.set(len(tw.rows) + tfLead)
		return nil
	}
	var picks []runner.Pick
	for _, r := range plan {
		sess := tk.Sessions[r.s]
		if r.way == wayContinue && isLive(sess) {
			tw.err = fmt.Sprintf("Run %d of %s is still working. Pick New for it, or wait until it ends.", sess.Run, repoName(sess))
			tw.set(slices.Index(tw.rows, r))
			return nil
		}
		picks = append(picks, runner.Pick{Session: sess.Session, How: tweakWays[r.way].Value})
	}
	ver, what := len(versions(tk))+1, planText(tk, plan)
	a.closeTweak()
	if a.live == nil || tw.t >= len(a.src) {
		return a.setToast(fmt.Sprintf("Demo: prompt v%d · %s", ver, what))
	}
	src, R := a.src[tw.t], a.live.R
	return a.act("Sending the tweak…", func() (string, error) {
		run, err := R.Tweak(src, picks, text)
		return fmt.Sprintf("Started %s run %d · prompt v%d · %s", tk.ID, run.Run, ver, what), err
	})
}

func repoName(s Sess) string {
	if s.Repo == "" {
		return "session"
	}
	return s.Repo
}

// tweakRowLine is one session of the box: repo, run, state, how full its context is, the way to pick,
// and a mark on the one that gets the prompt.
func (a *App) tweakRowLine(t Task, r tweakRow, w int, focused, lead bool) string {
	s := t.Sessions[r.s]
	sym, word, c := a.p.Badge(s.State)
	marker := " "
	if focused {
		marker = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
	}
	ctx := a.p.Muted(fmt.Sprintf("%-10s", "ctx —"))
	if u, ok := a.useOf(s); ok && u.Context > 0 {
		ctx = a.p.Fg(a.ctxColor(u.Percent())).Bold(true).Render(fmt.Sprintf("%-10s", fmt.Sprintf("ctx %d%%", u.Percent())))
	}
	left := marker + a.p.Strong(fmt.Sprintf("%-9s", plainFit(repoName(s), 8))) + a.p.Muted(fmt.Sprintf("r%-3d", s.Run)) +
		a.p.Fg(c).Render(fmt.Sprintf("%-13s", sym+" "+word)) + ctx
	tag := ""
	if lead {
		tag = a.p.Fg(a.p.T.Info).Bold(true).Render("  " + a.sym("←", "<") + " prompt")
	}
	room := max(w-ansi.StringWidth(left)-ansi.StringWidth(tag), 10)
	return ui.Fit(left+a.choiceLine(tweakWays, r.way, room, focused)+tag, w)
}

func (a *App) tweakView(h int) string {
	tw := a.tw
	t := a.tasks[tw.t]
	iw := a.w - 4
	many := len(tw.rows) > 1
	// Full needs about 17 lines plus the rows; below that the box drops its help lines, so Send stays on screen.
	compact := h-2 < 17+len(tw.rows)+map[bool]int{true: 3, false: 0}[many]
	sub := func(text string) []string {
		var out []string
		for _, l := range strings.Split(ansi.Wrap(text, iw-2, ""), "\n") {
			out = append(out, a.p.Muted("  "+l))
		}
		return out
	}
	title := func(s string) string { return a.p.Fg(a.p.T.Secondary).Bold(true).Render(s) }
	var lines []string
	if !compact {
		head := "Pick what the session does, write the new prompt, then Send."
		if many {
			head = "Pick what each session does and which one gets the prompt. Write the prompt, then Send."
		}
		lines = append(lines, ui.Fit(a.p.Muted(head), iw), "")
	}
	lines = append(lines, a.heading("Sessions", "", "", iw))
	for i, r := range tw.rows {
		lines = append(lines, a.tweakRowLine(t, r, iw, tw.cur == i, many && i == tw.lead))
	}
	if !compact && tw.cur < len(tw.rows) {
		lines = append(lines, sub(tweakWays[tw.rows[tw.cur].way].Hint)...)
	}
	if many {
		var opts []form.Opt
		for _, r := range tw.rows {
			opts = append(opts, form.Opt{Label: repoName(t.Sessions[r.s])})
		}
		if !compact {
			lines = append(lines, "")
		}
		lines = append(lines, title("Prompt to  ")+a.choiceLine(opts, tw.lead, iw-11, tw.at(tfLead)))
		if plan := tw.plan(); !compact && len(plan) > 0 && tw.rows[tw.lead].way != waySkip {
			lines = append(lines, sub(planText(t, plan)+". They talk to each other by session name.")...)
		}
	}
	all := versions(t)
	earlier := []string{a.heading("Earlier prompts", "", "", iw)}
	for i, p := range all {
		first, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
		earlier = append(earlier, ui.Fit(a.p.Muted(fmt.Sprintf("v%d ", i+1))+a.p.Plain(first), iw))
	}
	fixed := 5 // the prompt title, the two borders of the box, and the buttons
	if !compact {
		fixed += 3 // a blank line before the prompt title and before the buttons, and a spare
	}
	room := h - 2 - len(lines) - fixed
	if !compact && room-len(earlier)-1 >= 3 {
		room -= len(earlier) + 1
	} else {
		earlier = nil
	}
	tw.area.SetWidth(iw - 4)
	tw.area.SetHeight(max(min(room, 10), 1))
	border := a.p.Fg(a.p.T.Border)
	if tw.at(tfPrompt) {
		border = a.p.Fg(a.p.T.BorderFocus)
	}
	if !compact {
		lines = append(lines, "")
	}
	lines = append(lines, a.heading("New prompt", fmt.Sprintf("v%d", len(all)+1), "", iw), border.Render("╭"+strings.Repeat("─", iw-2)+"╮"))
	for _, l := range strings.Split(tw.area.View(), "\n") {
		lines = append(lines, border.Render("│ ")+ui.Fit(l, iw-4)+border.Render(" │"))
	}
	lines = append(lines, border.Render("╰"+strings.Repeat("─", iw-2)+"╯"))
	if !compact {
		lines = append(lines, "")
	}
	button := func(f int, label string) string {
		if tw.at(f) {
			return a.p.Seg("[ "+label+" ]", a.p.T.BorderFocus, true, true)
		}
		return a.p.Muted("[ " + label + " ]")
	}
	lines = append(lines, button(tfSend, "Send")+"  "+button(tfCancel, "Cancel"))
	if len(earlier) > 0 {
		lines = append(append(lines, ""), earlier...)
	}
	return a.p.Panel("Tweak · "+t.ID+" · "+t.Title, lines, a.w, h, true)
}

func (a *App) tweakFooter() []string {
	k := a.keyHint
	tw := a.tw
	switch {
	case tw.cur < len(tw.rows):
		return []string{k("←→", "choose"), k("tab", "next"), k("esc", "cancel")}
	case tw.at(tfLead):
		return []string{k("←→", "who gets the prompt"), k("tab", "next"), k("esc", "cancel")}
	case tw.at(tfPrompt):
		return []string{k("tab", "to Send"), k("shift+tab", "back"), k("esc", "cancel")}
	}
	return []string{k("enter", "press"), k("←→", "switch"), k("shift+tab", "back"), k("esc", "cancel")}
}

// openPrompts shows every prompt version of task t.
func (a *App) openPrompts(t int) {
	a.promptT, a.promptFrom, a.mode, a.scroll = t, a.mode, mPrompts, 0
}

// promptLines is every version in full: the task prompt first, then each tweak with its run.
func (a *App) promptLines(iw int) []string {
	t := a.tasks[a.promptT]
	var lines []string
	for i, p := range versions(t) {
		head := fmt.Sprintf("v%d · task prompt", i+1)
		if p.How != "task" {
			head = fmt.Sprintf("v%d · run %d · %s · %s", i+1, p.Run, p.How, p.When)
		}
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, a.p.Fg(a.p.T.Secondary).Bold(true).Render(head))
		for _, l := range strings.Split(ansi.Wrap(p.Text, iw, ""), "\n") {
			lines = append(lines, a.p.Plain(l))
		}
	}
	return lines
}

func (a *App) promptsView(h int) string {
	t := a.tasks[a.promptT]
	lines := a.promptLines(a.w - 4)
	off := min(a.scroll, max(len(lines)-(h-2), 0))
	return a.p.Panel(fmt.Sprintf("Prompts · %s · %s · %d versions", t.ID, t.Title, len(versions(t))), lines[off:], a.w, h, true)
}

func (a *App) promptsKey(m tea.KeyPressMsg) tea.Cmd {
	last := max(len(a.promptLines(a.w-4))-(a.h-3-2), 0)
	switch {
	case a.is(m, "back"), a.is(m, "prompts"):
		a.mode = a.promptFrom
	case a.is(m, "up"):
		a.scroll = max(a.scroll-1, 0)
	case a.is(m, "down"):
		a.scroll = min(a.scroll+1, last)
	case a.is(m, "quit"):
		a.quit = true
	}
	return nil
}
