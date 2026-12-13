package tui

import (
	"time"

	"orch/internal/tui/ui"
)

// Fake data for `orch demo`. M2 replaces it with real data.

type Sess struct {
	Run     int
	When    string
	Trigger string
	State   ui.State
	Short   string
	Why     string // for Needs you: "permission prompt"
	Age     string
	Log     []string
	ID      string // short id; empty when Claude no longer lists the session
	Session string // full session id
	Started time.Time
}

type Task struct {
	ID, Title, Project, Model, Effort, Access, Schedule, Next, Prompt string
	Count                                                             int
	Scheduled, Done                                                   bool
	Sessions                                                          []Sess
}

// Row is one selectable line on Home.
type Row struct {
	Section    string
	Task, Sess int // Sess -1: an upcoming run
	Info, When string
}

var sectionOrder = []string{"NEEDS YOU", "RUNNING", "UPCOMING", "RECENT"}

var flakyLog = []string{
	"Running pytest tests/test_retry.py -k backoff, 20 runs",
	"run 17/20 ... ok",
	"run 18/20 ... ok",
	"run 19/20 ... FAILED  assert delay == 4 (got 3)",
	"Found it: the backoff uses integer division.",
	"",
	"Claude wants to run:",
	"  python -m pytest tests/test_retry.py -x",
	"Allow?  (waiting for you)",
}

func demoTasks() []Task {
	prompt := "The test `test_retry_backoff` fails about one run in ten. Find the cause. Fix it. Run the test 20 times to prove it. Do not change other tests."
	done := []string{"Renamed 14 keys in config.py", "Updated 3 tests", "All 212 tests pass.", "Done. Ready for review."}
	return []Task{
		{ID: "T12", Title: "Fix flaky test", Project: "previa-api", Model: "sonnet", Effort: "high", Access: "acceptEdits", Count: 3, Prompt: prompt,
			Sessions: []Sess{
				sess(3, "Today 14:32", "manual", ui.Needs, "3b1c…", "permission prompt", "12m", flakyLog),
				sess(2, "Yesterday 07:30", "manual", ui.Ready, "60ed…", "", "1d", done),
				sess(1, "Dec 11 07:30", "manual", ui.Failed, "9a77…", "", "2d", []string{"Could not reproduce the failure.", "Error: tests/test_retry.py not found"}),
			}},
		{ID: "T14", Title: "Add retry to client", Project: "previa-api", Model: "opus", Effort: "high", Access: "acceptEdits", Count: 1, Prompt: "Add exponential retry to the HTTP client. Keep the public API the same.",
			Sessions: []Sess{sess(1, "Today 14:40", "manual", ui.Working, "c0de…", "", "4m", []string{"Reading client/http.py", "Editing client/http.py", "Writing tests/test_client_retry.py"})}},
		{ID: "T21", Title: "Weekly digest", Project: "vault", Model: "haiku", Effort: "low", Access: "dontAsk", Count: 1, Prompt: "Summarize this week's notes.",
			Sessions: []Sess{sess(1, "Today 14:43", "manual", ui.Working, "d1ce…", "", "1m", []string{"Reading 31 notes", "Writing digest…"})}},
		{ID: "T09", Title: "Rename config keys", Project: "infra", Model: "sonnet", Effort: "medium", Access: "acceptEdits", Count: 2, Done: true, Prompt: "Rename the old config keys to the new names.",
			Sessions: []Sess{sess(2, "Today 13:30", "manual", ui.Ready, "a65f…", "", "1h", done), sess(1, "Dec 11 09:00", "manual", ui.Ready, "b10c…", "", "2d", done)}},
		{ID: "T18", Title: "Lint sweep", Project: "previa-api", Model: "haiku", Effort: "low", Access: "dontAsk", Count: 1, Prompt: "Run the linter and fix easy problems.",
			Sessions: []Sess{sess(1, "Today 11:30", "manual", ui.Failed, "e4d2…", "", "3h", []string{"Error: ruff is not installed", "Stopped."})}},
		{ID: "T20", Title: "Morning brief", Project: "vault", Model: "haiku", Effort: "low", Access: "dontAsk", Schedule: "Weekdays 07:30", Next: "in 14h · Mon 07:30", Count: 9, Scheduled: true, Prompt: "Write my morning brief from today's tasks.",
			Sessions: []Sess{sess(9, "Fri 07:30", "schedule", ui.Ready, "f00d…", "", "3d", done)}},
		{ID: "T22", Title: "Backup check", Project: "infra", Model: "sonnet", Effort: "low", Access: "dontAsk", Schedule: "Wednesdays 02:00", Next: "in 2d · Wed 02:00", Count: 4, Scheduled: true, Prompt: "Check that last night's backup ran.",
			Sessions: []Sess{sess(4, "Wed 02:00", "schedule", ui.Ready, "baad…", "", "5d", done)}},
	}
}

func demoRows() []Row {
	return []Row{
		{"NEEDS YOU", 0, 0, "permission", ""},
		{"RUNNING", 1, 0, "working", ""},
		{"RUNNING", 2, 0, "working", ""},
		{"UPCOMING", 5, -1, "in 14h", "Mon 07:30"},
		{"UPCOMING", 6, -1, "in 2d", "Wed 02:00"},
		{"UPCOMING", 5, -1, "in 2d 14h", "Tue 07:30"},
		{"RECENT", 3, 0, "ready", ""},
		{"RECENT", 4, 0, "failed", ""},
	}
}

var effortWords = map[string]string{"low": "Quick", "medium": "Balanced", "high": "Thorough", "xhigh": "Very thorough", "max": "Maximum"}
var accessWords = map[string]string{"manual": "Ask for everything", "acceptEdits": "Edits allowed", "auto": "Automatic",
	"dontAsk": "Never ask", "plan": "Plan only", "bypassPermissions": "No checks"}

func sess(run int, when, trigger string, state ui.State, short, why, age string, log []string) Sess {
	return Sess{Run: run, When: when, Trigger: trigger, State: state, Short: short, Why: why, Age: age, Log: log}
}

// demoCalendar makes a believable month around `now` for `orch demo`.
func demoCalendar(from time.Time, days int, now time.Time) []CalEntry {
	var out []CalEntry
	at := func(d time.Time, hh, mm int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, d.Location())
	}
	add := func(t time.Time, text, id string, failed bool) {
		switch {
		case t.After(now):
			out = append(out, CalEntry{At: t, Text: id + " " + text, Kind: CalRun, Task: id})
		case failed:
			out = append(out, CalEntry{At: t, Text: id + " " + text, Kind: CalRan, State: ui.Failed, Task: id})
		default:
			out = append(out, CalEntry{At: t, Text: id + " " + text, Kind: CalRan, State: ui.Ready, Task: id})
		}
	}
	today := startOfDay(now)
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i)
		switch wd := d.Weekday(); {
		case wd >= time.Monday && wd <= time.Friday:
			add(at(d, 7, 30), "Morning brief", "T20", d.YearDay()%11 == 0)
		}
		if d.Weekday() == time.Wednesday {
			add(at(d, 2, 0), "Backup check", "T22", false)
		}
		if d.Weekday() == time.Friday {
			add(at(d, 17, 0), "Weekly digest", "T21", false)
		}
		if n := int(d.Sub(today).Hours() / 24); n < 0 && n%3 == 0 && n > -20 {
			out = append(out, CalEntry{At: at(d, 14, 10), Text: "T12 Fix flaky test", Kind: CalRan, State: ui.Ready, Task: "T12"})
			if n%2 == 0 {
				out = append(out, CalEntry{At: at(d, 16, 45), Text: "T12 Fix flaky test", Kind: CalRan, State: ui.Failed, Task: "T12"})
			}
		}
	}
	vault := map[int][]string{
		-2: {"Call the bank"}, 0: {"Prepare sprint demo"}, 1: {"Read Go chapter 4"},
		3: {"Renew passport", "Pay electricity bill", "Dentist at 16:00", "Book flights"},
		6: {"Write weekly review"}, 9: {"Send invoice"}, 14: {"Plan next quarter", "Update CV"},
	}
	for n, texts := range vault {
		d := today.AddDate(0, 0, n)
		for _, t := range texts {
			if !d.Before(from) && d.Before(from.AddDate(0, 0, days)) {
				out = append(out, CalEntry{At: d, Text: t, Kind: CalVault, Overdue: n < 0})
			}
		}
	}
	if !today.Before(from) && today.Before(from.AddDate(0, 0, days)) {
		out = append(out, CalEntry{At: at(today, 10, 20), Text: "T12 Fix flaky test", Kind: CalRan, State: ui.Ready, Task: "T12"},
			CalEntry{At: at(today, 18, 0), Text: "T18 Lint sweep", Kind: CalRun, Task: "T18"})
	}
	if d := today.AddDate(0, 0, 2); !d.Before(from) && d.Before(from.AddDate(0, 0, days)) {
		out = append(out, CalEntry{At: at(d, 9, 0), Text: "T14 Add retry to client", Kind: CalRun, Task: "T14"})
	}
	return out
}
