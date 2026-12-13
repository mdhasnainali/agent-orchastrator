package tui

import (
	tea "charm.land/bubbletea/v2"
	"testing"
	"time"

	"orch/internal/claudecli"
	"orch/internal/task"
	"orch/internal/tui/ui"
)

func TestBuild(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	at := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339) }
	tasks := []task.Task{
		{ID: "T1", Title: "Fix", Enabled: true},
		{ID: "T2", Title: "Brief", Enabled: true, Schedule: "30 7 * * *"},
	}
	runs := map[string][]task.Run{
		"T1": {{Run: 1, At: at(30), SessionID: "s-old", ShortID: "old"}, {Run: 2, At: at(1), SessionID: "s-live", ShortID: "live"},
			{At: at(1), Trigger: "schedule", Skipped: "busy"}},
	}
	agents := []claudecli.Session{
		{ID: "live", SessionID: "s-live", State: "blocked", Kind: "background"},
		{ID: "hand", SessionID: "s-hand", Name: "manual chat", Kind: "interactive", Status: "idle", StartedAt: now.UnixMilli()},
	}
	snap := Build(tasks, func(id string) []task.Run { return runs[id] }, agents, now)

	if got := snap.Tasks[0].Count; got != 2 {
		t.Errorf("Count = %d, want 2 (skipped line not counted)", got)
	}
	if s := snap.Tasks[0].Sessions; s[0].Run != 2 || s[0].State != ui.Needs || s[1].Why != "chat only" || s[1].ID != "" {
		t.Errorf("sessions wrong: %+v", s)
	}
	sections := map[string]int{}
	for _, r := range snap.Rows {
		sections[r.Section]++
	}
	if sections["NEEDS YOU"] != 1 || sections["UPCOMING"] != 8 || sections["OTHER SESSIONS"] != 1 || sections["RECENT"] != 0 {
		t.Errorf("sections = %v", sections)
	}
	if want := "in 19h"; snap.Tasks[1].Next[:6] != want {
		t.Errorf("Next = %q, want prefix %q", snap.Tasks[1].Next, want)
	}
	if h := snap.Tasks[2]; !h.Hand || !h.Sessions[0].Hand {
		t.Errorf("hand session not marked: %+v", h)
	}
}

// The live app must render real data at every size, and an empty live app must not panic.
func TestLiveRenders(t *testing.T) {
	now := time.Now()
	tasks := []task.Task{{ID: "T1", Title: "Fix", Enabled: true, Schedule: "30 7 * * *", Prompt: "p"}}
	runs := []task.Run{{Run: 1, At: now.Add(-time.Hour).Format(time.RFC3339), SessionID: "s1", ShortID: "s1"}}
	agents := []claudecli.Session{{ID: "s1", SessionID: "s1", State: "blocked"}, {ID: "h", SessionID: "h2", Name: "hand", Kind: "interactive", Status: "idle", StartedAt: now.UnixMilli()}}
	snap := Build(tasks, func(string) []task.Run { return runs }, agents, now)
	for _, sz := range sizes {
		for _, keys := range [][]string{nil, {"w"}, {"2"}, {"2", "tab"}, {"x"}, {"j", "j"}} {
			a := NewLive(Live{})
			a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			a.Update(loadedMsg{snap: snap})
			press(a, keys...)
			a.render()
		}
		e := NewLive(Live{})
		e.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		e.Update(loadedMsg{})
		press(e, "2", "w", "x", "enter")
		e.render()
	}
}
