package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"orch/internal/task"
	"orch/internal/tui/ui"
	"orch/internal/vault"
)

func (a *App) calendarView(h int) string {
	if a.live == nil {
		return a.p.Panel("Calendar", []string{"", a.p.Muted("The calendar shows scheduled runs and dated vault tasks.")}, a.w, h, true)
	}
	y, mo, d := time.Now().Date()
	start := time.Date(y, mo, d, 0, 0, 0, 0, time.Local)
	byDay := make([][]CalEntry, 7)
	for _, e := range a.snap.Cal {
		if n := int(e.At.Sub(start).Hours() / 24); n >= 0 && n < 7 {
			byDay[n] = append(byDay[n], e)
		}
	}
	entry := func(e CalEntry, w int) string {
		if e.Vault {
			return ui.Fit(a.p.Fg(a.p.T.Warn).Render("○ ")+a.p.Plain(e.Text), w)
		}
		return ui.Fit(a.p.Fg(a.p.T.Info).Render(e.At.Format("15:04")+" ")+a.p.Plain(e.Text), w)
	}
	if a.w >= 100 {
		colW := (a.w - 4) / 7
		var cols [7][]string
		for d := 0; d < 7; d++ {
			day := start.AddDate(0, 0, d)
			head := a.p.Strong(day.Format("Mon 2"))
			if d == 0 {
				head = a.p.Fg(a.p.T.BorderFocus).Bold(true).Render("Today " + day.Format("2"))
			}
			cols[d] = append(cols[d], ui.Fit(head, colW-1), a.p.Muted(strings.Repeat("─", colW-2)))
			for _, e := range byDay[d] {
				cols[d] = append(cols[d], entry(e, colW-1))
			}
		}
		var lines []string
		for r := 0; r < h-2; r++ {
			line := ""
			for d := 0; d < 7; d++ {
				cell := ""
				if r < len(cols[d]) {
					cell = cols[d][r]
				}
				line += ui.Fit(cell, colW)
			}
			lines = append(lines, line)
		}
		return a.p.Panel("Calendar · this week", lines, a.w, h, true)
	}
	var lines []string
	for d := 0; d < 7; d++ {
		day := start.AddDate(0, 0, d)
		lines = append(lines, a.p.Strong(day.Format("Mon Jan 2")))
		if len(byDay[d]) == 0 {
			lines = append(lines, a.p.Muted("  —"))
		}
		for _, e := range byDay[d] {
			lines = append(lines, "  "+entry(e, a.w-8))
		}
	}
	return a.p.Panel("Calendar · this week", window(lines, 0, h-2), a.w, h, true)
}

func (a *App) learnView(h int) string {
	var lines []string
	switch {
	case a.live == nil:
		lines = []string{"", a.p.Muted("Learning tracks from your vault show here.")}
	case !a.snap.VaultOn:
		lines = []string{"", a.p.Plain("The vault is off."), a.p.Muted("Set vault.path in config.yaml to show your learning tracks.")}
	case len(a.snap.Tracks) == 0:
		lines = []string{"", a.p.Muted("No tracks found.")}
	default:
		cur := clamp(a.learnCur, len(a.snap.Tracks))
		var rows []string
		for i, t := range a.snap.Tracks {
			t := t
			state := ui.Todo
			if t.State == "active" {
				state = ui.Scheduled
			}
			text := func(sel bool) string {
				c := a.p.T.TextMuted
				if t.State == "active" {
					c = a.p.T.OK
				}
				return a.p.Seg(plainFit(t.Name, 26), a.p.T.Text, sel, sel) + a.p.Seg(plainFit(t.State, 8), c, false, sel) +
					a.p.Seg(t.Next, a.p.T.TextMuted, false, sel)
			}
			rows = append(rows, a.p.Row(i == cur, true, state, a.w-4, text))
		}
		lines = window(rows, cur, h-4-len(a.snap.Warn))
		for _, w := range a.snap.Warn {
			lines = append(lines, a.p.Fg(a.p.T.Warn).Render("▲ "+w))
		}
	}
	return a.p.Panel("Learn", lines, a.w, h, true)
}

func (a *App) learnKey(m tea.KeyPressMsg) tea.Cmd {
	n := len(a.snap.Tracks)
	switch {
	case a.is(m, "up"):
		a.learnCur = clamp(a.learnCur-1, n)
	case a.is(m, "down"):
		a.learnCur = clamp(a.learnCur+1, n)
	case a.is(m, "enter") && a.live != nil && n > 0:
		return a.startLearning(a.snap.Tracks[clamp(a.learnCur, n)])
	}
	return nil
}

// startLearning runs one session in the vault folder. The first prompt is the track's `next` text.
// The task file lives in orch's tasks folder, so nothing is written to the vault.
func (a *App) startLearning(tr vault.Track) tea.Cmd {
	R := a.live.R
	existing := a.src
	return a.act("Starting "+tr.Name+"…", func() (string, error) {
		var tk task.Task
		for _, t := range existing {
			if t.VaultRef == tr.Name {
				tk = t
			}
		}
		if tk.ID == "" {
			tk = task.Task{Title: tr.Name, Kind: "learn", Status: "todo", Project: "vault", VaultRef: tr.Name,
				Isolate: false, Start: "new", Enabled: true, Created: time.Now().Format("2006-01-02")}
		}
		if strings.TrimSpace(tr.Next) == "" {
			return "", fmt.Errorf("track %q has no next step", tr.Name)
		}
		tk.Prompt = tr.Next
		if err := R.Store.Save(&tk); err != nil {
			return "", err
		}
		run, err := R.Run(tk, "manual")
		return fmt.Sprintf("Started %s run %d", tr.Name, run.Run), err
	})
}
