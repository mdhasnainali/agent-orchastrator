package tui

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/goal"
	"orch/internal/task"
	"orch/internal/tui/ui"
)

// goalRows are the indexes into a.tasks of the tasks that are goals.
func (a *App) goalRows() []int {
	var out []int
	for i, t := range a.src {
		if t.Kind == "goal" && i < len(a.tasks) {
			out = append(out, i)
		}
	}
	return out
}

// goalNow is the newest session of goal task i: its index, or -1.
func (a *App) goalNow(i int) int {
	if len(a.tasks[i].Sessions) == 0 {
		return -1
	}
	return 0 // Build lists sessions newest first
}

// goalWork is the task the keys of goal i act on: its plan task while the plan is not done, else the goal.
func (a *App) goalWork(i int) int {
	if p, ok := a.planOf(a.src[i]); ok && p.Status != "done" {
		if j := a.taskIndex(p.ID); j >= 0 && j < len(a.src) {
			return j
		}
	}
	return i
}

func (a *App) goalsView(h int) string {
	if a.live == nil {
		return a.p.Panel("Goals", []string{a.p.Muted("Book goals show here in the real app."), "",
			a.p.Plain("A goal teaches you a book one part at a time, with a quiz after each part.")}, a.w, h, true)
	}
	rows := a.goalRows()
	if len(rows) == 0 {
		return a.p.Panel("Goals", []string{a.p.Muted("No goals yet."), "",
			a.p.Plain("Press n to make one: a book PDF, a folder for your notes, and a time for the session."),
			a.p.Muted("Each session teaches one part, then quizzes you. The next part opens only after you pass.")}, a.w, h, true)
	}
	a.goalCur = clamp(a.goalCur, len(rows))
	table := a.goalTable(rows, a.w-4)
	top := min(len(table)+2, max(h/3, 5))
	list := a.p.Panel(fmt.Sprintf("Goals · %d", len(rows)), append(table[:1], window(table[1:], a.goalCur, top-3)...), a.w, top, true)
	i := rows[a.goalCur]
	detail := a.goalDetail(i, a.w-4)
	return list + "\n" + a.p.Panel(a.src[i].ID+" · "+a.src[i].Title, window(detail, 0, h-top-2), a.w, h-top, false)
}

// goalTable is a header and one row per goal. Columns that do not fit are left out, least important first.
func (a *App) goalTable(rows []int, w int) []string {
	type col struct {
		head string
		w    int
		cell func(i int, st goal.State) (string, color.Color)
	}
	cols := map[string]col{
		"goal": {"Goal", 26, func(i int, _ goal.State) (string, color.Color) { return a.src[i].Title, a.p.T.TextStrong }},
		"progress": {"Progress", 16, func(_ int, st goal.State) (string, color.Color) {
			if len(st.Parts) == 0 {
				return "—", a.p.T.TextMuted
			}
			return fmt.Sprintf("%s %d/%d", bar(st.Passed, len(st.Parts), 8), st.Passed, len(st.Parts)), a.p.T.Info
		}},
		"state": {"State", 13, func(_ int, st goal.State) (string, color.Color) { return st.Word(), a.goalColor(st) }},
		"score": {"Last score", 12, func(_ int, st goal.State) (string, color.Color) {
			if st.Score == "" {
				return "—", a.p.T.TextMuted
			}
			return strings.TrimSuffix(st.Score, "%") + "%", a.p.T.Text
		}},
		"next": {"Next session", 14, func(i int, _ goal.State) (string, color.Color) {
			if !a.src[i].Enabled {
				return "paused", a.p.T.Warn
			}
			return a.when(a.tasks[i].NextAt), a.p.T.Info
		}},
		"now": {"Now", 14, func(i int, _ goal.State) (string, color.Color) {
			i = a.goalWork(i)
			if s := a.goalNow(i); s >= 0 {
				switch st := a.tasks[i].Sessions[s].State; st {
				case ui.Needs, ui.Working, ui.Ready:
					sym, word, c := a.p.Badge(st)
					return sym + " " + strings.ToLower(word), c
				}
			}
			return "—", a.p.T.TextMuted
		}},
	}
	priority := []string{"goal", "state", "next", "progress", "now", "score"}
	display := []string{"goal", "progress", "state", "score", "now", "next"}
	room, use := w-2, map[string]bool{}
	for _, id := range priority {
		if cols[id].w <= room {
			use[id], room = true, room-cols[id].w
		}
	}
	head := "  "
	for _, id := range display {
		if use[id] {
			head += a.p.Muted(ui.Fit(cols[id].head, cols[id].w))
		}
	}
	lines := []string{head}
	for n, i := range rows {
		sel, st := n == a.goalCur, a.snap.Goals[a.src[i].ID]
		marker := " "
		if sel {
			marker = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("▌")
		}
		row := marker + a.p.Seg(" ", nil, false, sel)
		for k, id := range display {
			if use[id] {
				text, fg := cols[id].cell(i, st)
				row += a.p.Seg(ui.Fit(ui.Fit(text, cols[id].w-1), cols[id].w), fg, k == 0, sel) // one space between columns
			}
		}
		lines = append(lines, row+a.p.Seg(strings.Repeat(" ", max(room, 0)), nil, false, sel))
	}
	return lines
}

func (a *App) goalColor(st goal.State) color.Color {
	switch st.Word() {
	case "failed":
		return a.p.T.Danger
	case "passed", "finished":
		return a.p.T.OK
	case "no plan yet":
		return a.p.T.Warn
	}
	return a.p.T.Info
}

// bar is a progress bar of n out of total in w cells.
func bar(n, total, w int) string {
	full := 0
	if total > 0 {
		full = n * w / total
	}
	return strings.Repeat("█", full) + strings.Repeat("░", w-full)
}

// goalDetail is the lower panel: where the goal lives, its rules, the plan and the last results.
func (a *App) goalDetail(i, w int) []string {
	t, st := a.src[i], a.snap.Goals[a.src[i].ID]
	label := func(l string) string { return a.p.Muted(ui.Fit(l, 11)) }
	sessions := goal.Describe(t.Schedule)
	if !t.Enabled {
		sessions += " · paused (p resumes)"
	} else if next := a.tasks[i].NextAt; !next.IsZero() {
		sessions += " · next " + a.when(next)
	}
	now := "no plan yet: press r, then a, to make it with Claude"
	if p, ok := a.planOf(t); ok && p.Status != "done" {
		now = fmt.Sprintf("no plan yet: %s makes it with you. Press r to start it, a to answer; approve it to finish.", p.ID)
	}
	if st.Planned {
		now = fmt.Sprintf("%d of %d parts passed", st.Passed, len(st.Parts))
		if st.Part != "" {
			now += " · part " + st.Part + " · " + st.Status
		}
		if st.Attempt != "" {
			now += " · attempt " + st.Attempt
		}
		if st.Score != "" {
			now += " · last score " + strings.TrimSuffix(st.Score, "%") + "%"
		}
	}
	discord := "off · set discord: in config.yaml to get news and answer from your phone"
	if a.cfg().Discord.TokenFile != "" {
		discord = "on · news and answers in this task's thread"
	}
	lines := []string{
		label("Folder") + a.p.Plain(config.Tilde(config.ExpandHome(t.Dir))),
		label("Sessions") + a.p.Plain(sessions),
		label("Progress") + a.p.Fg(a.goalColor(st)).Render(now),
		label("Rules") + a.p.Plain(strings.Join(slices.DeleteFunc(slices.Clone(st.Rules), func(r string) bool { return strings.HasPrefix(r, "Book:") }), " · ")),
		label("Discord") + a.p.Plain(discord),
	}
	if len(st.Parts) > 0 {
		lines = append(lines, "", a.rule(fmt.Sprintf("Plan · %d of %d passed", st.Passed, len(st.Parts)), w))
		next := true
		for _, p := range st.Parts {
			switch {
			case p.Done:
				lines = append(lines, "  "+a.p.Fg(a.p.T.OK).Render("✓ ")+a.p.Plain(p.Text))
			case next:
				next = false
				lines = append(lines, "  "+a.p.Fg(a.p.T.Info).Bold(true).Render("▸ "+p.Text))
			default:
				lines = append(lines, "  "+a.p.Muted("  "+p.Text))
			}
		}
	}
	if len(st.Log) > 0 {
		lines = append(lines, "", a.rule("Results", w))
		from := max(len(st.Log)-5, 0)
		for _, l := range st.Log[from:] {
			c := a.p.T.Text
			switch {
			case strings.Contains(l, "PASS"):
				c = a.p.T.OK
			case strings.Contains(l, "FAIL"):
				c = a.p.T.Danger
			}
			lines = append(lines, "  "+a.p.Fg(c).Render(l))
		}
	}
	for n := range lines {
		lines[n] = ui.Fit(lines[n], w)
	}
	return lines
}

func (a *App) goalKey(m tea.KeyPressMsg) tea.Cmd {
	is := func(id string) bool { return a.is(m, id) }
	if is("new") {
		return a.openGoalEditor()
	}
	rows := a.goalRows()
	if a.live == nil || len(rows) == 0 {
		return nil
	}
	i := rows[clamp(a.goalCur, len(rows))]
	w := a.goalWork(i) // attach, stop, run and enter use the open plan first
	t, s, R := a.src[i], a.goalNow(w), a.live.R
	switch {
	case is("up"):
		a.goalCur = clamp(a.goalCur-1, len(rows))
	case is("down"):
		a.goalCur = clamp(a.goalCur+1, len(rows))
	case is("enter"):
		a.openTaskPage(w, max(s, 0))
	case is("notes"):
		return a.openNotes(i)
	case is("attach"):
		if s < 0 {
			return a.setToast("No session yet. Press r to start one.")
		}
		return a.attach(w, s)
	case is("run"):
		if _, ok := a.planOf(t); !ok && !a.snap.Goals[t.ID].Planned { // its plan task was deleted: make a new one
			return tea.Batch(a.setToast("Making a plan task…"), func() tea.Msg {
				p := goal.PlanTask(config.ExpandHome(t.Dir), t.Title, t.ID)
				p.Model, p.Effort = t.Model, t.Effort
				if err := R.Store.Save(&p); err != nil {
					return actionMsg{err: err}
				}
				return a.runGoal(p, "Made the plan task "+p.ID+". ")()
			})
		}
		return tea.Batch(a.setToast("Starting "+a.src[w].ID+"…"), a.runGoal(a.src[w], ""))
	case is("pause"):
		return a.act("", func() (string, error) {
			cur, err := R.Store.Get(t.ID)
			if err != nil {
				return "", err
			}
			cur.Enabled = !cur.Enabled
			word := map[bool]string{true: "Resumed", false: "Paused"}[cur.Enabled]
			return word + " " + t.ID + " · " + t.Title, R.Store.Save(&cur)
		})
	case is("rules"):
		return tea.ExecProcess(a.editorCommand(config.ExpandHome(t.Dir)+"/GOAL.md"), func(err error) tea.Msg { return reloadMsg{err} })
	case is("edit"):
		return a.openTaskForm(t, true)
	case is("stop") && s >= 0:
		return a.askStop(w, s)
	case is("delete"):
		return a.askDelete(i)
	}
	return nil
}

func (a *App) openGoalEditor() tea.Cmd {
	if a.live == nil {
		return a.setToast("Goals need the real app.")
	}
	g := form.NewGoal(a.cfg())
	a.pe, a.mode = &projEdit{ed: g, g: g, title: "New goal", noun: "goal", save: a.goalSave, cur: "title", inputs: map[string]*lineInput{}, area: newArea(a),
		sections: map[string]string{"title": "Goal", "notes": "Instructions", "every": "Sessions", "model_family": "Model", "plan": "Start"}}, mProject
	return nil
}

// goalSave makes the folder and the task, then starts the plan session when you asked for it.
func (a *App) goalSave() tea.Cmd {
	pe := a.pe
	if err := pe.ed.Check(); err != nil {
		pe.err = err.Error()
		var p *form.Problem
		if errors.As(err, &p) {
			if _, ok := pe.field(p.Field); ok {
				pe.cur = p.Field
			}
		}
		return nil
	}
	g, R := pe.g.Build(), a.live.R
	if old, ok := goal.Of(a.src, g.Dir); ok {
		pe.err, pe.cur = fmt.Sprintf("%s · %s already uses this folder. Open it on the Goals tab, or pick another folder.", old.ID, old.Title), "dir"
		return nil
	}
	schedule, err := goal.Schedule(g.Every, g.At, a.clock())
	if err != nil {
		pe.err = err.Error()
		return nil
	}
	t := goal.Task(g.Dir, g.Title, schedule)
	t.Model, t.Effort = g.Model, g.Effort
	if _, err := form.Validate(R.Cfg, t); err != nil {
		pe.err = err.Error()
		return nil
	}
	a.mode, a.pe = mMain, nil
	a.goTab(tabGoals)
	made := func() tea.Msg {
		if err := goal.New(g.Dir, g.PDF, g.Title, g.Every, g.Notes); err != nil {
			return actionMsg{err: err, goal: pe}
		}
		if err := R.Store.Save(&t); err != nil {
			return actionMsg{err: err, goal: pe}
		}
		if goal.Read(g.Dir).Planned { // a folder that already has a plan needs no plan task
			return actionMsg{toast: fmt.Sprintf("Made %s · %s. Sessions run %s.", t.ID, t.Title, goal.Describe(schedule))}
		}
		p := goal.PlanTask(g.Dir, g.Title, t.ID)
		p.Model, p.Effort = t.Model, t.Effort
		if err := R.Store.Save(&p); err != nil {
			return actionMsg{err: err}
		}
		if !g.PlanNow {
			return actionMsg{toast: fmt.Sprintf("Made %s · %s and its plan task %s. Press r to start the plan.", t.ID, t.Title, p.ID)}
		}
		return a.runGoal(p, fmt.Sprintf("Made %s and its plan task %s. ", t.ID, p.ID))()
	}
	return tea.Batch(a.setToast("Making "+g.Title+"…"), made)
}

// planOf is the plan task of goal t, if it has one.
func (a *App) planOf(t task.Task) (task.Task, bool) {
	for _, p := range a.src {
		if p.Kind == "plan" && p.Goal == t.ID {
			return p, true
		}
	}
	return task.Task{}, false
}

// runGoal starts a session of goal t. When Claude does not trust the folder yet, it asks to fix that first.
func (a *App) runGoal(t task.Task, prefix string) tea.Cmd {
	R := a.live.R
	return func() tea.Msg {
		run, err := R.Run(t, "manual")
		if claudecli.NotTrusted(err) {
			return actionMsg{trust: &t}
		}
		if err != nil {
			return actionMsg{err: fmt.Errorf("%s%s did not start: %w", prefix, t.ID, err)}
		}
		return actionMsg{toast: fmt.Sprintf("%sStarted %s run %d. Press a to answer it.", prefix, t.ID, run.Run)}
	}
}

// askTrust offers to open claude in the folder of t, so you can answer its trust question once. Then t runs.
func (a *App) askTrust(t task.Task) tea.Cmd {
	dir := config.ExpandHome(t.Dir)
	a.overlay, a.yes = oConfirm, true
	a.ask = &confirm{"Trust this folder", []string{
		a.p.Strong("Claude has not trusted this folder yet:"),
		a.p.Plain(config.Tilde(dir)),
		"",
		a.p.Plain("Claude opens there now. Accept its trust question,"),
		a.p.Plain("then type /exit. The session starts after that."),
	}, "Open claude", func() tea.Cmd {
		cmd := a.live.R.Claude.Interactive()
		cmd.Dir = dir
		return tea.ExecProcess(cmd, func(error) tea.Msg { return a.runGoal(t, "")() })
	}, nil}
	return nil
}
