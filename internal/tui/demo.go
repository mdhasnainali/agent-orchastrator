package tui

import (
	"time"

	"orch/internal/transcript"
	"orch/internal/tui/ui"
)

// Fake data for `orch demo`. M2 replaces it with real data.

type Sess struct {
	Run       int
	When      string
	Trigger   string
	State     ui.State
	Short     string
	Why       string // for Needs you: "permission prompt"
	Age       string
	Log       []string
	ID        string // short id; empty when Claude no longer lists the session
	Session   string // full session id
	Started   time.Time
	Repo      string            // the repo of a project task's session; "" for a task with no project
	Continued bool              // a later run continued this session; that run's row has its state
	Name      string            // session name, also the branch of a project task
	Dir       string            // folder the session ran in
	Use       *transcript.Usage // demo data; a live session is read from its file
}

type Task struct {
	ID, Title, Project, Model, Effort, Access, Schedule, Next, Prompt string
	Count                                                             int
	Scheduled, Done                                                   bool
	NextAt                                                            time.Time // the next planned run; zero when none
	Sessions                                                          []Sess
	Status                                                            string   // todo | review | done, from the task file
	Repeat                                                            bool     // it has a cron schedule; it stays off the board
	Tweaks                                                            []Prompt // the prompts you sent after the task prompt, oldest first
	Lead                                                              []string // the task's repos, the one that gets the prompt first
	Skipped                                                           string   // when and why the newest scheduled start did not happen; "" when it did
}

// Prompt is one version of what a task was told: the task prompt, or a tweak.
type Prompt struct {
	Run  int    // the run that got it; 0 for the task prompt
	How  string // task | continue | fork
	When string
	Text string
}

// versions is every prompt of the task: the task prompt first, then each tweak.
func versions(t Task) []Prompt {
	return append([]Prompt{{How: "task", Text: t.Prompt}}, t.Tweaks...)
}

// version is the number of the prompt that run n got: its tweak, else the task prompt (1).
func version(t Task, run int) int {
	for i, p := range t.Tweaks {
		if p.Run == run {
			return i + 2
		}
	}
	return 1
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
		{ID: "T12", Title: "Fix flaky test", Project: "previa-api", Model: "claude-sonnet-5-5", Effort: "high", Access: "acceptEdits", Count: 3, Prompt: prompt, Status: "review",
			Tweaks: []Prompt{{Run: 3, How: "continue", When: "Today 14:32", Text: "Good find. Keep the public API the same, and add a test for a zero delay."}},
			Sessions: []Sess{
				sess(3, "Today 14:32", "continue", ui.Needs, "3b1c…", "permission prompt", "12m", flakyLog),
				used(sess(2, "Yesterday 07:30", "manual", ui.Ready, "60ed…", "", "1d", done), "claude-sonnet-5-5", 21400, 2300000, 96000, 41, 38, 19, "Found it: the backoff used integer division. I changed it to float math, ran the test 20 times and it passed every time. I did not change other tests."),
				used(sess(1, "Dec 11 07:30", "manual", ui.Failed, "9a77…", "", "2d", []string{"Could not reproduce the failure.", "Error: tests/test_retry.py not found"}), "claude-sonnet-5-5", 3100, 210000, 24000, 9, 7, 3, "I could not find tests/test_retry.py, so I stopped."),
			}},
		{ID: "T14", Title: "Add retry to client", Project: "previa-api", Model: "claude-opus-5-5", Effort: "high", Access: "acceptEdits", Count: 1, Status: "review", Prompt: "Add exponential retry to the HTTP client. Keep the public API the same.",
			Sessions: []Sess{sess(1, "Today 14:40", "manual", ui.Working, "c0de…", "", "4m", []string{"Reading client/http.py", "Editing client/http.py", "Writing tests/test_client_retry.py"})}},
		{ID: "T21", Title: "Weekly digest", Project: "vault", Model: "claude-haiku-5-5", Effort: "low", Access: "dontAsk", Count: 1, Status: "review", Prompt: "Summarize this week's notes.",
			Sessions: []Sess{sess(1, "Today 14:43", "manual", ui.Working, "d1ce…", "", "1m", []string{"Reading 31 notes", "Writing digest…"})}},
		{ID: "T09", Title: "Rename config keys", Project: "infra", Model: "claude-sonnet-5-5", Effort: "medium", Access: "acceptEdits", Count: 2, Done: true, Status: "done", Prompt: "Rename the old config keys to the new names.",
			Sessions: []Sess{used(sess(2, "Today 13:30", "manual", ui.Ready, "a65f…", "", "1h", done), "claude-sonnet-5-5", 15800, 1700000, 148000, 33, 29, 14, "Renamed 14 keys in config.py and updated 3 tests. All 212 tests pass. The branch is ready for review."), used(sess(1, "Dec 11 09:00", "manual", ui.Ready, "b10c…", "", "2d", done), "claude-opus-5-5", 42000, 6100000, 231000, 77, 81, 52, "Renamed the keys in 14 places. The tests pass.")}},
		{ID: "T18", Title: "Lint sweep", Project: "previa-api", Model: "claude-haiku-5-5", Effort: "low", Access: "dontAsk", Count: 1, Status: "review", Prompt: "Run the linter and fix easy problems.",
			Sessions: []Sess{sess(1, "Today 11:30", "manual", ui.Failed, "e4d2…", "", "3h", []string{"Error: ruff is not installed", "Stopped."})}},
		{ID: "T20", Title: "Morning brief", Project: "vault", Model: "claude-haiku-5-5", Effort: "low", Access: "dontAsk", Schedule: "Weekdays 07:30", Next: "in 14h · Mon 07:30", NextAt: time.Now().Add(14 * time.Hour), Count: 9, Scheduled: true, Repeat: true, Prompt: "Write my morning brief from today's tasks.",
			Sessions: []Sess{used(sess(9, "Fri 07:30", "schedule", ui.Ready, "f00d…", "", "3d", done), "claude-haiku-5-5", 4200, 380000, 41000, 12, 10, 2, "Morning brief: 3 tasks due today, 1 overdue.")}},
		{ID: "T22", Title: "Backup check", Project: "infra", Model: "claude-sonnet-5-5", Effort: "low", Access: "dontAsk", Schedule: "Wednesdays 02:00", Next: "in 2d · Wed 02:00", NextAt: time.Now().Add(48 * time.Hour), Count: 4, Scheduled: true, Repeat: true, Prompt: "Check that last night's backup ran.",
			Sessions: []Sess{used(sess(4, "Wed 02:00", "schedule", ui.Ready, "baad…", "", "5d", done), "claude-sonnet-5-5", 2600, 260000, 33000, 8, 6, 2, "Last night's backup ran at 02:00 and finished in 11 minutes.")}},
		{ID: "T23", Title: "Write release notes", Project: "previa-api", Model: "claude-sonnet-5-5", Effort: "medium", Access: "acceptEdits", Status: "todo",
			Scheduled: true, NextAt: time.Now().Add(50 * time.Hour), Prompt: "Write the release notes for v2.4 from the merged pull requests."},
		{ID: "T24", Title: "Update README", Project: "previa-api", Model: "claude-sonnet-5-5", Effort: "low", Access: "acceptEdits", Count: 1, Status: "review", Prompt: "Update the README for the new retry settings.",
			Sessions: []Sess{used(sess(1, "Today 12:10", "manual", ui.Ready, "77aa…", "", "2h", done), "claude-sonnet-5-5", 5200, 420000, 38000, 11, 9, 4, "Updated the README: a new section on retry settings, with two examples.")}},
		{ID: "T25", Title: "Bump dependencies", Project: "previa-api", Model: "claude-haiku-5-5", Effort: "low", Access: "acceptEdits", Count: 1, Status: "todo", Prompt: "Bump the minor versions of all dependencies. Run the tests.",
			Sessions: []Sess{used(sess(1, "Yesterday 16:00", "manual", ui.Ready, "5eed…", "", "1d", done), "claude-haiku-5-5", 3900, 300000, 29000, 9, 8, 3, "Bumped 6 packages. Two tests fail on the new httpx; I stopped there.")}},
		{ID: "T26", Title: "Add login page", Project: "abc", Model: "claude-sonnet-5-5", Effort: "high", Access: "acceptEdits", Count: 2, Status: "review", Lead: []string{"be", "fe"},
			Prompt: "Add a login page. The backend needs a /login endpoint; the frontend needs the form.",
			Sessions: []Sess{
				inRepo(used(sess(1, "Today 09:40", "manual", ui.Ready, "be71…", "", "5h", done), "claude-sonnet-5-5", 31000, 3400000, 124000, 58, 61, 41, "The /login endpoint is done, with tests. I told the fe session the request shape."), "be", "add-login-page-3f2a"),
				inRepo(used(sess(1, "Today 09:40", "manual", ui.Ready, "fe0c…", "", "5h", done), "claude-sonnet-5-5", 9000, 900000, 24000, 17, 15, 22, "The login form calls /login and shows errors."), "fe", "fe-add-login-page-3f2a"),
			}},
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

// inRepo puts a demo session in a repo of a project task, with its session (and branch) name.
func inRepo(s Sess, repo, name string) Sess {
	s.Repo, s.Name, s.Dir = repo, name, "~/work/abc/"+repo+"/.worktrees/"+name
	return s
}

// used gives a demo session the numbers that a real session file would give.
func used(s Sess, model string, out, cacheRead, ctx, turns, tools, mins int, result string) Sess {
	s.Use = &transcript.Usage{Models: []string{model}, Turns: turns, ToolCalls: tools, Input: turns * 3, Output: out, CacheRead: cacheRead,
		CacheWrite: ctx / 8, Context: ctx, First: s.Started, Last: s.Started.Add(time.Duration(mins) * time.Minute), Result: result}
	return s
}

func sess(run int, when, trigger string, state ui.State, short, why, age string, log []string) Sess {
	return Sess{Run: run, When: when, Trigger: trigger, State: state, Short: short, Why: why, Age: age, Log: log, Started: time.Now().Add(-demoAge(age))}
}

// demoAge reads the fake ages above: 12m, 3h, 2d.
func demoAge(s string) time.Duration {
	n := 0
	for _, c := range s[:len(s)-1] {
		n = n*10 + int(c-'0')
	}
	return time.Duration(n) * map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour}[s[len(s)-1]]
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
