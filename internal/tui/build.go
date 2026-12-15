package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"orch/internal/claudecli"
	"orch/internal/task"
	"orch/internal/tui/ui"
	"orch/internal/vault"
)

// Snapshot is everything the screens need, built from real data.
type Snapshot struct {
	Tasks []Task
	Src   []task.Task // Src[i] is the task file of Tasks[i]; Tasks beyond len(Src) are hand-started sessions
	Rows  []Row
	Next  string // "T20 Morning brief in 14h", for the footer
	Bad   []task.Broken

	VaultOn bool
	Items   []vault.Item // open dated vault tasks, for the calendar
	Tracks  []vault.Track
	Warn    []string
}

// sessionState maps Claude's state words to our states.
func sessionState(s claudecli.Session) ui.State {
	st := s.State
	if st == "" {
		st = map[string]string{"waiting": "blocked", "idle": "done"}[s.Status]
		if st == "" {
			st = "working"
		}
	}
	switch st {
	case "blocked":
		return ui.Needs
	case "done":
		return ui.Ready
	case "failed":
		return ui.Failed
	case "stopped":
		return ui.Stopped
	}
	return ui.Working
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func until(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("in %dm", max(int(d.Minutes()), 1))
	case d < 48*time.Hour:
		return fmt.Sprintf("in %dh", int(d.Hours()))
	}
	h := int(d.Hours())
	if r := h % 24; r > 0 {
		return fmt.Sprintf("in %dd %dh", h/24, r)
	}
	return fmt.Sprintf("in %dd", h/24)
}

func dayWord(t, now time.Time) string {
	y, m, d := now.Date()
	switch ty, tm, td := t.Date(); {
	case ty == y && tm == m && td == d:
		return "Today " + t.Format("15:04")
	case t.After(now.AddDate(0, 0, -1).Truncate(24*time.Hour)) && now.Sub(t) < 48*time.Hour:
		return "Yesterday " + t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

func orDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

type upcoming struct {
	task int
	at   time.Time
}

// Build joins task files, runs files and `claude agents --json` into the screen data.
func Build(tasks []task.Task, runsOf func(id string) []task.Run, agents []claudecli.Session, now time.Time) Snapshot {
	byID := map[string]claudecli.Session{}
	for _, s := range agents {
		byID[s.SessionID] = s
	}
	snap := Snapshot{Src: tasks}
	var ups []upcoming
	for i, t := range tasks {
		runs := runsOf(t.ID)
		vt := Task{ID: t.ID, Title: t.Title, Project: t.Project, Model: orDefault(t.Model), Effort: orDefault(t.Effort),
			Access: orDefault(t.Permission), Prompt: t.Prompt, Done: t.Status == "done", Scheduled: t.Schedule != "" || t.At != "",
			Status: t.Status, Repeat: t.Schedule != "", Lead: t.RepoOrder()}
		for _, r := range runs {
			if n := len(vt.Tweaks); r.Prompt != "" && (n == 0 || vt.Tweaks[n-1].Run != r.Run) { // one version per run, even with many repos
				at, _ := time.Parse(time.RFC3339, r.At)
				vt.Tweaks = append(vt.Tweaks, Prompt{Run: r.Run, How: r.Trigger, When: dayWord(at, now), Text: r.Prompt})
			}
		}
		newest := map[string]int{} // session id → the run of its newest line; a continue reuses the id
		for j := len(runs) - 1; j >= 0; j-- {
			r := runs[j]
			if r.SessionID == "" {
				continue
			}
			vt.Count++
			at, _ := time.Parse(time.RFC3339, r.At)
			sess := Sess{Run: r.Run, When: dayWord(at, now), Trigger: r.Trigger, Short: r.ShortID, ID: r.ShortID,
				Session: r.SessionID, Age: ago(now.Sub(at)), Started: at, State: ui.Stopped, Why: "chat only", Repo: r.Repo, Name: r.Name, Dir: r.Dir}
			if a, ok := byID[r.SessionID]; ok {
				sess.State, sess.Why = sessionState(a), ""
				if sess.State == ui.Needs {
					sess.Why = "waiting for you"
				}
			} else {
				sess.ID = ""
			}
			if later, ok := newest[r.SessionID]; ok {
				sess.State, sess.Why, sess.ID, sess.Continued = ui.Stopped, fmt.Sprintf("continued in run %d", later), "", true
			} else {
				newest[r.SessionID] = r.Run
			}
			vt.Sessions = append(vt.Sessions, sess)
		}
		if n := len(runs); n > 0 && runs[n-1].Skipped != "" {
			at, _ := time.Parse(time.RFC3339, runs[n-1].At)
			vt.Skipped = dayWord(at, now) + " · " + runs[n-1].Skipped
		}
		if vt.Schedule = t.Schedule; t.Schedule != "" && !t.Enabled {
			vt.Schedule += " (off)"
		}
		if t.Enabled && t.Schedule != "" {
			tick := now
			for n := 0; n < 8; n++ {
				next, err := gronx.NextTickAfter(t.Schedule, tick, false)
				if err != nil {
					break
				}
				if n == 0 {
					vt.NextAt = next
				}
				ups = append(ups, upcoming{i, next})
				tick = next
			}
		}
		if at, err := time.ParseInLocation("2006-01-02T15:04", t.At, now.Location()); err == nil {
			// A one-time task: planned while its time is ahead; after that it ran, or it was missed.
			vt.Schedule, vt.Scheduled = "once, "+at.Format("Jan 2 15:04"), t.Schedule != ""
			ran := slices.ContainsFunc(vt.Sessions, func(s Sess) bool { return !s.Started.Before(at) })
			switch {
			case !t.Enabled:
				vt.Schedule += " (off)"
			case at.After(now):
				vt.Scheduled = true
				ups = append(ups, upcoming{i, at})
				if vt.NextAt.IsZero() || at.Before(vt.NextAt) {
					vt.NextAt = at
				}
			case ran:
				vt.Schedule += " · ran"
			default:
				vt.Schedule += " · missed"
			}
		}
		snap.Tasks = append(snap.Tasks, vt)
	}
	sort.Slice(ups, func(a, b int) bool { return ups[a].at.Before(ups[b].at) })
	if len(ups) > 8 {
		ups = ups[:8]
	}
	first := map[int]bool{}
	for _, u := range ups {
		if !first[u.task] {
			first[u.task] = true
			snap.Tasks[u.task].Next = until(u.at.Sub(now)) + " · " + u.at.Format("Mon 15:04")
		}
	}
	// Rows: one per session of the last 24 hours, plus every live session.
	for i, vt := range snap.Tasks {
		for j, s := range vt.Sessions {
			info := strings.ToLower(map[ui.State]string{ui.Needs: "waiting", ui.Working: "working", ui.Ready: "ready", ui.Failed: "failed", ui.Stopped: "stopped"}[s.State])
			switch {
			case s.State == ui.Needs:
				snap.Rows = append(snap.Rows, Row{"NEEDS YOU", i, j, info, ""})
			case s.State == ui.Working:
				snap.Rows = append(snap.Rows, Row{"RUNNING", i, j, info, ""})
			case now.Sub(s.Started) < 24*time.Hour && s.Why != "chat only" && !s.Continued:
				snap.Rows = append(snap.Rows, Row{"RECENT", i, j, info, ""})
			}
		}
	}
	for _, u := range ups {
		snap.Rows = append(snap.Rows, Row{"UPCOMING", u.task, -1, until(u.at.Sub(now)), u.at.Format("Mon 15:04")})
	}
	if len(ups) > 0 {
		u := ups[0]
		snap.Next = fmt.Sprintf("%s %s %s", snap.Tasks[u.task].ID, snap.Tasks[u.task].Title, until(u.at.Sub(now)))
	}
	return snap
}

func badgeWord(s ui.State) string {
	return map[ui.State]string{ui.Needs: "waiting", ui.Working: "working", ui.Ready: "ready", ui.Failed: "failed", ui.Stopped: "stopped"}[s]
}

// Calendar lists planned runs and dated vault tasks from `from` for `days` days. Planned runs
// before `now` are left out: what really ran shows from the sessions instead.
func Calendar(tasks []task.Task, items []vault.Item, from time.Time, days int, now time.Time) []CalEntry {
	to := from.AddDate(0, 0, days)
	var out []CalEntry
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		name := t.ID + " " + t.Title
		if t.At != "" {
			if at, err := time.ParseInLocation("2006-01-02T15:04", t.At, from.Location()); err == nil && !at.Before(from) && at.Before(to) && !at.Before(now) {
				out = append(out, CalEntry{At: at, Text: name, Kind: CalRun, Task: t.ID})
			}
		}
		if t.Schedule == "" {
			continue
		}
		tick := from.Add(-time.Second)
		if now.After(tick) {
			tick = now
		}
		for n := 0; n < 500; n++ {
			next, err := gronx.NextTickAfter(t.Schedule, tick, false)
			if err != nil || !next.Before(to) {
				break
			}
			out = append(out, CalEntry{At: next, Text: name, Kind: CalRun, Task: t.ID})
			tick = next
		}
	}
	today := startOfDay(now)
	for _, it := range items {
		if !it.Due.IsZero() && !it.Due.Before(from) && it.Due.Before(to) && !it.Done {
			out = append(out, CalEntry{At: it.Due, Text: it.Text, Kind: CalVault, Overdue: it.Due.Before(today)})
		}
	}
	sortEntries(out)
	return out
}
