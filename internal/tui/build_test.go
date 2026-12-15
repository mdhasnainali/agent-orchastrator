package tui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
	"time"

	"orch/internal/claudecli"
	"orch/internal/runner"
	"orch/internal/task"
	"orch/internal/tui/ui"
	"orch/internal/vault"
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
	if sections["NEEDS YOU"] != 1 || sections["UPCOMING"] != 8 || sections["RECENT"] != 0 {
		t.Errorf("sections = %v", sections)
	}
	if want := "in 19h"; snap.Tasks[1].Next[:6] != want {
		t.Errorf("Next = %q, want prefix %q", snap.Tasks[1].Next, want)
	}
	if len(snap.Tasks) != 2 {
		t.Errorf("sessions not started by orch must not be listed: %d tasks", len(snap.Tasks))
	}
	if n := liveCount(snap.Tasks[0]); n != 1 {
		t.Errorf("liveCount = %d, want 1", n)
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
		for _, keys := range [][]string{nil, {"w"}, {"3"}, {"3", "tab"}, {"2"}, {"x"}, {"j", "j"}} {
			a := NewLive(Live{})
			a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			a.Update(loadedMsg{snap: snap})
			press(a, keys...)
			a.render()
		}
		e := NewLive(Live{})
		e.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		e.Update(loadedMsg{})
		press(e, "3", "w", "x", "enter")
		e.render()
	}
}

func runnerWithStore(s task.Store) runner.Runner { return runner.Runner{Store: s} }

func TestCalendarAndVaultViews(t *testing.T) {
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local) // a Monday
	tasks := []task.Task{
		{ID: "T1", Title: "Brief", Enabled: true, Schedule: "30 7 * * 1-5"},
		{ID: "T2", Title: "Off", Enabled: false, Schedule: "0 8 * * *"},
		{ID: "T3", Title: "Once", Enabled: true, At: "2026-12-16T09:00"},
	}
	items := []vault.Item{{Text: "call the bank", Due: from.AddDate(0, 0, 2)}, {Text: "far away", Due: from.AddDate(0, 0, 30)}}
	count := func(es []CalEntry) (runs, vaultItems int) {
		for _, e := range es {
			if e.Kind == CalVault {
				vaultItems++
			} else {
				runs++
			}
		}
		return
	}
	if runs, v := count(Calendar(tasks, items, from, 7, from)); runs != 5+1 || v != 1 {
		t.Fatalf("runs=%d vault=%d", runs, v)
	}
	// On Wednesday noon the runs up to Wednesday morning are in the past, the one-off run too.
	wed := from.AddDate(0, 0, 2).Add(12 * time.Hour)
	late := append(items, vault.Item{Text: "overdue", Due: from})
	cal := Calendar(tasks, late, from, 7, wed)
	if runs, v := count(cal); runs != 2 || v != 2 {
		t.Fatalf("after noon: runs=%d vault=%d (%+v)", runs, v, cal)
	}
	if !cal[0].Overdue || cal[0].Text != "overdue" {
		t.Errorf("first entry should be the overdue vault task: %+v", cal[0])
	}
	for _, sz := range sizes {
		for _, on := range []bool{false, true} {
			a := NewLive(Live{})
			a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			snap := Snapshot{Items: items, VaultOn: on}
			if on {
				snap.Tracks = []vault.Track{{Name: "Learn Go", State: "active", Next: "Warm-up quiz"}, {Name: "Learn Rust", State: "parked"}}
				snap.Warn = []string{"3 active tracks. Your rule is at most 2."}
			}
			a.Update(loadedMsg{snap: snap, daemon: true})
			for _, tab := range []string{"2", "4", "5"} {
				press(a, tab, "j", "j", "v", "j", "enter", "v")
				if lines := strings.Split(a.render(), "\n"); len(lines) != sz[1] {
					t.Errorf("tab %s %dx%d: %d lines", tab, sz[0], sz[1], len(lines))
				}
			}
		}
	}
}

// Build reads the status, keeps repeating tasks apart, and lists tweak prompts as versions v2, v3 in run order.
func TestBuildPromptVersions(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour).Format(time.RFC3339)
	tasks := []task.Task{{ID: "T1", Title: "Fix", Prompt: "fix it", Status: "review"}, {ID: "T2", Title: "Brief", Schedule: "30 7 * * *"}}
	runs := []task.Run{{Run: 1, At: at, SessionID: "a"}, {Run: 2, At: at, SessionID: "b", Trigger: "continue", Prompt: "add a test"},
		{Run: 3, At: at, SessionID: "c", Trigger: "fork", Prompt: "try plan B"}}
	snap := Build(tasks, func(id string) []task.Run {
		if id == "T1" {
			return runs
		}
		return nil
	}, nil, now)
	tk := snap.Tasks[0]
	v := versions(tk)
	if len(v) != 3 || v[0].Text != "fix it" || v[1].How != "continue" || v[2].Text != "try plan B" || v[2].Run != 3 {
		t.Errorf("versions = %+v", v)
	}
	if version(tk, 1) != 1 || version(tk, 2) != 2 || version(tk, 3) != 3 {
		t.Error("each run must map to the prompt it got")
	}
	if column(tk) != colReview || taskState(tk) != ui.Review || column(snap.Tasks[1]) != -1 {
		t.Errorf("T1 column=%d state=%v; T2 column=%d", column(tk), taskState(tk), column(snap.Tasks[1]))
	}
}

// A continue reuses the session id: the newest line has the state, the older line says "continued in run 2".
func TestBuildContinuedSession(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour).Format(time.RFC3339)
	tasks := []task.Task{{ID: "T1", Title: "Login", Project: "p", Repos: []string{"be", "fe"}, Lead: "fe"}}
	runs := []task.Run{{Run: 1, At: at, SessionID: "be-1", Repo: "be"}, {Run: 1, At: at, SessionID: "fe-1", Repo: "fe"},
		{Run: 2, At: at, SessionID: "be-1", Repo: "be", Trigger: "continue", Prompt: "fix"}}
	agents := []claudecli.Session{{ID: "be", SessionID: "be-1", State: "working", Kind: "background"}}
	snap := Build(tasks, func(string) []task.Run { return runs }, agents, now)
	tk := snap.Tasks[0]
	s := tk.Sessions
	if s[0].Run != 2 || s[0].State != ui.Working || s[0].Continued || !s[2].Continued || s[2].Why != "continued in run 2" || s[2].State == ui.Working {
		t.Errorf("sessions = %+v", s)
	}
	if n := liveCount(tk); n != 1 || len(snap.Rows) != 1 {
		t.Errorf("one live session: liveCount=%d rows=%d", n, len(snap.Rows))
	}
	if runCount(tk) != 2 || len(versions(tk)) != 2 || strings.Join(tk.Lead, ",") != "fe,be" {
		t.Errorf("runs=%d versions=%d lead=%v", runCount(tk), len(versions(tk)), tk.Lead)
	}
}
