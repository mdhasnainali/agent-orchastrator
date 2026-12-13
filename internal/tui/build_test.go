package tui

import (
	tea "charm.land/bubbletea/v2"
	"testing"
	"time"

	"orch/internal/claudecli"
	"orch/internal/runner"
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

func TestLinkHandSession(t *testing.T) {
	store := task.Store{Dir: t.TempDir()}
	tk := task.Task{Title: "Target", Prompt: "p", Enabled: true}
	store.Save(&tk)
	now := time.Now()
	agents := []claudecli.Session{{ID: "h1", SessionID: "hand-1", Name: "mine", Kind: "background", State: "done", StartedAt: now.UnixMilli()}}
	snap := Build([]task.Task{tk}, func(string) []task.Run { return nil }, agents, now)

	a := NewLive(Live{R: runnerWithStore(store)})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	a.Update(loadedMsg{snap: snap, daemon: true})
	press(a, "j") // the only rows: Upcoming none, Other sessions 1 -> cursor already on it
	a.homeCur = len(a.visibleRows()) - 1
	press(a, "a")
	if a.overlay != oLink {
		t.Fatal("link overlay did not open")
	}
	cmd := a.linkKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		if b, ok := c().(tea.BatchMsg); ok {
			for _, x := range b {
				run(x)
			}
		}
	}
	run(cmd)
	runs, _ := store.ReadRuns(tk.ID)
	if len(runs) != 1 || runs[0].Trigger != "linked" || runs[0].SessionID != "hand-1" {
		t.Fatalf("runs = %+v", runs)
	}
}

func runnerWithStore(s task.Store) runner.Runner { return runner.Runner{Store: s} }
