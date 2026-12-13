// Package form is the logic of the task form: fields, plain-word options, checks, preview.
// The screen that draws it is in internal/tui.
package form

import (
	"fmt"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/task"
)

// Problem is an error that points at the field to fix.
type Problem struct{ Field, Msg string }

func (p *Problem) Error() string { return p.Msg }

func problem(field, format string, args ...any) error {
	return &Problem{field, fmt.Sprintf(format, args...)}
}

// Validate checks a task before it is saved. It returns an error or an empty hint.
func Validate(cfg config.Config, t task.Task) (hint string, err error) {
	switch {
	case strings.TrimSpace(t.Title) == "":
		return "", problem("title", "the title is empty")
	case strings.TrimSpace(t.Prompt) == "":
		return "", problem("prompt", "the prompt is empty")
	case strings.ContainsAny(t.Model, " \t"):
		return "", problem("model_custom", "the model name must not contain spaces")
	case t.Schedule != "" && !gronx.New().IsValid(t.Schedule):
		return "", problem("cron", "%q is not a valid cron line", t.Schedule)
	case t.Permission == "dontAsk" && len(t.AllowedTools) == 0:
		return "", problem("tools", "Never ask needs at least one allowed tool, or Claude can do nothing. Pick a tool set or another permission")
	}
	if _, ok := cfg.Project(t.Project); !ok {
		return "", problem("project", "project %q is not in config.yaml", t.Project)
	}
	if t.Schedule != "" && t.Permission != "dontAsk" {
		hint = "This task will stop at Needs you when it needs approval."
	}
	return hint, nil
}

// Preview is the exact command that a run would use.
func Preview(cfg config.Config, t task.Task) string {
	spec := claudecli.Spec{Name: t.SessionName(1), Prompt: t.Prompt, Model: t.Model, Effort: t.Effort,
		Permission: t.Permission, AllowedTools: t.AllowedTools, AddDirs: t.AddDirs, Isolate: t.Isolate,
		Start: t.Start, BaseSession: t.BaseSession}
	if spec.Start == "resume" || spec.Start == "fork" {
		spec.BaseSession = "<session-id>"
	}
	args, err := claudecli.BuildArgs(spec)
	if err != nil {
		return err.Error()
	}
	short := make([]string, len(args))
	for i, a := range args {
		if i == len(args)-1 && len(a) > 40 {
			a = a[:40] + "…"
		}
		short[i] = fmt.Sprintf("%q", a)
	}
	return "cd " + projectPath(cfg, t.Project) + "\nclaude " + strings.Join(short, " ")
}

func projectPath(cfg config.Config, name string) string { p, _ := cfg.Project(name); return p.Path }

// Kind is how a field is edited.
type Kind int

const (
	Text   Kind = iota // one line
	Area               // many lines
	Choice             // pick one option with left and right
)

// Opt is one choice. Value is what is stored; Label is the plain word.
type Opt struct{ Label, Value, Hint string }

// Field is one row of the form.
type Field struct {
	ID, Label, Hint, Placeholder string
	Kind                         Kind
	Opts                         []Opt
}

const other = "__other"

var (
	efforts = []Opt{{"Default", "", "Claude picks the effort."}, {"Quick", "low", ""}, {"Balanced", "medium", ""},
		{"Thorough", "high", ""}, {"Very thorough", "xhigh", ""}, {"Maximum", "max", ""}}
	permissions = []Opt{
		{"Ask for everything", "manual", "Claude asks before it edits or runs anything."},
		{"Edits allowed", "acceptEdits", "Claude may edit files. It asks before other actions."},
		{"Automatic", "auto", "Claude's auto mode decides what needs a check."},
		{"Never ask", "dontAsk", "Anything that needs approval is refused. Good for scheduled tasks."},
		{"Plan only", "plan", "Claude makes a plan and does not change files."},
	}
	bypass = Opt{"No checks", "bypassPermissions", "Claude does everything without asking. Only use it in a sandbox."}
	tools  = []Opt{
		{"None", "none", "No tool runs without asking."},
		{"Read only", "read", "Read, Grep, Glob: Claude may look at files and search."},
		{"Read and edit", "edit", "Adds Edit and Write."},
		{"Read, edit and git", "git", "Adds Bash(git *): git commands only."},
		{"Custom…", other, "Your own list, for example Read,Grep,Bash(git *)."},
	}
	toolLists = map[string][]string{
		"none": {}, "read": {"Read", "Grep", "Glob"}, "edit": {"Read", "Grep", "Glob", "Edit", "Write"},
		"git": {"Read", "Grep", "Glob", "Edit", "Write", "Bash(git *)"},
	}
	whens = []Opt{{"Save only", "save", "Run it later with r."}, {"Run now", "now", "Starts a session as soon as you save."},
		{"Once", "once", "Runs one time at the date and time you give."}, {"Repeat", "repeat", "Runs again and again on a schedule."}}
	repeats  = []Opt{{"Every day", "day", ""}, {"Weekdays", "weekdays", "Monday to Friday."}, {"Every week", "week", ""}, {"Custom cron", "custom", "A cron line: minute hour day month weekday."}}
	weekdays = []Opt{{"Mon", "1", ""}, {"Tue", "2", ""}, {"Wed", "3", ""}, {"Thu", "4", ""}, {"Fri", "5", ""}, {"Sat", "6", ""}, {"Sun", "0", ""}}
	catchups = []Opt{{"Skip it", "skip", "A run that was missed is not made up."}, {"Run once when back", "run_once", "One run starts when the machine is on again."}}
	yesNo    = []Opt{{"Yes", "yes", "Keeps this task's changes apart from your own work."}, {"No", "no", "Claude works in the project folder itself."}}
)

// Form holds the values of the fields. The screen reads Fields and writes Vals.
type Form struct {
	Cfg          config.Config
	In           task.Task
	Vals         map[string]string // field id -> text, or the value of the chosen option
	Templates    []string          // template names; offered for new tasks only
	TemplateText func(name string) string
	start        map[string]string
}

// New fills the form from a task. An empty task (ID "") is a new task.
func New(cfg config.Config, in task.Task, templates []string) *Form {
	f := &Form{Cfg: cfg, In: in, Templates: templates, Vals: map[string]string{}}
	if in.ID == "" {
		in.Isolate, in.Enabled, in.Start, in.Catchup, in.Kind, in.Status = true, true, "new", "skip", "code", "todo"
		in.Created = time.Now().Format("2006-01-02")
		if in.Project == "" {
			if names := cfg.ProjectNames(); len(names) > 0 {
				in.Project = names[0]
			}
		}
		f.In = in
	}
	proj, _ := cfg.Project(in.Project)
	v := f.Vals
	v["template"], v["title"], v["prompt"], v["project"] = "", in.Title, in.Prompt, in.Project
	v["model"], v["effort"] = pick(in.Model, proj.Model), pick(in.Effort, proj.Effort)
	if in.ID != "" {
		v["model"], v["effort"] = in.Model, in.Effort
	}
	if v["model"] != "" && !contains(cfg.Models, v["model"]) {
		v["model_custom"], v["model"] = v["model"], other
	}
	v["permission"] = pick(in.Permission, proj.Permission, "manual")
	v["tools"] = "none"
	for name, list := range toolLists {
		if len(in.AllowedTools) > 0 && strings.Join(list, ",") == strings.Join(in.AllowedTools, ",") {
			v["tools"] = name
		}
	}
	if v["tools"] == "none" && len(in.AllowedTools) > 0 {
		v["tools"], v["tools_custom"] = other, strings.Join(in.AllowedTools, ", ")
	}
	v["isolate"] = map[bool]string{true: "yes", false: "no"}[f.In.Isolate]
	v["when"], v["repeat"], v["weekday"], v["clock"] = "save", "day", "1", "07:30"
	switch {
	case in.Schedule != "":
		v["when"] = "repeat"
		if r, d, c, ok := parseCron(in.Schedule); ok {
			v["repeat"], v["weekday"], v["clock"] = r, d, c
		} else {
			v["repeat"], v["cron"] = "custom", in.Schedule
		}
	case in.At != "":
		v["when"], v["once_at"] = "once", strings.Replace(in.At, "T", " ", 1)
	}
	v["catchup"] = pick(f.In.Catchup, "skip")
	f.start = map[string]string{}
	for k, x := range v {
		f.start[k] = x
	}
	return f
}

func pick(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Dirty is true when a value differs from what the form started with.
func (f *Form) Dirty() bool {
	for k, v := range f.Vals {
		if f.start[k] != v {
			return true
		}
	}
	return false
}

func (f *Form) modelOpts() []Opt {
	out := []Opt{{"Default", "", "Claude picks the model."}}
	for _, m := range f.Cfg.Models {
		out = append(out, Opt{m, m, ""})
	}
	return append(out, Opt{"Other…", other, "Type a model name."})
}

// Fields are the rows to show now. Rows that do not apply are left out.
func (f *Form) Fields() []Field {
	v := f.Vals
	var out []Field
	add := func(fl Field) { out = append(out, fl) }
	if len(f.Templates) > 0 && f.In.ID == "" {
		opts := []Opt{{"Blank", "", "Start with an empty prompt."}}
		for _, n := range f.Templates {
			opts = append(opts, Opt{n, n, "Fills the prompt with this saved text."})
		}
		add(Field{ID: "template", Label: "Start from", Kind: Choice, Opts: opts})
	}
	add(Field{ID: "title", Label: "Title", Kind: Text, Placeholder: "A short name, for example Fix flaky test",
		Hint: "Used for the file name and the session name."})
	add(Field{ID: "prompt", Label: "Prompt", Kind: Area, Placeholder: "What should Claude do? Be specific about the goal.",
		Hint: "ctrl+e opens your editor. ctrl+o asks Claude to improve the text."})
	var projects []Opt
	for _, n := range f.Cfg.ProjectNames() {
		p, _ := f.Cfg.Project(n)
		projects = append(projects, Opt{n, n, p.Path})
	}
	perms := append([]Opt{}, permissions...)
	if f.Cfg.AllowBypassPermissions {
		perms = append(perms, bypass)
	}
	add(Field{ID: "project", Label: "Project", Kind: Choice, Opts: projects})
	add(Field{ID: "model", Label: "Model", Kind: Choice, Opts: f.modelOpts()})
	if v["model"] == other {
		add(Field{ID: "model_custom", Label: "Model name", Kind: Text, Placeholder: "for example claude-sonnet-5-5"})
	}
	add(Field{ID: "effort", Label: "Effort", Kind: Choice, Opts: efforts, Hint: "Higher is slower and uses more of your limit."})
	add(Field{ID: "permission", Label: "Permissions", Kind: Choice, Opts: perms})
	add(Field{ID: "tools", Label: "Allowed tools", Kind: Choice, Opts: tools})
	if v["tools"] == other {
		add(Field{ID: "tools_custom", Label: "Tool list", Kind: Text, Placeholder: "Read,Grep,Bash(git *)"})
	}
	add(Field{ID: "isolate", Label: "Git worktree", Kind: Choice, Opts: yesNo})
	add(Field{ID: "when", Label: "When", Kind: Choice, Opts: whens})
	switch v["when"] {
	case "once":
		add(Field{ID: "once_at", Label: "Date and time", Kind: Text, Placeholder: "2026-12-14 09:00", Hint: "Year-month-day hour:minute, in your local time."})
	case "repeat":
		add(Field{ID: "repeat", Label: "Repeat", Kind: Choice, Opts: repeats})
		switch v["repeat"] {
		case "week":
			add(Field{ID: "weekday", Label: "Day", Kind: Choice, Opts: weekdays})
			fallthrough
		case "day", "weekdays":
			add(Field{ID: "clock", Label: "Time", Kind: Text, Placeholder: "07:30", Hint: "Hour:minute, 24-hour clock."})
		default:
			add(Field{ID: "cron", Label: "Cron line", Kind: Text, Placeholder: "30 7 * * 1-5", Hint: "minute hour day-of-month month day-of-week"})
		}
	}
	if v["when"] == "once" || v["when"] == "repeat" {
		add(Field{ID: "catchup", Label: "If missed", Kind: Choice, Opts: catchups, Hint: "What to do with a run that was missed because the machine was off."})
	}
	return out
}

// Selected is the option of a choice field that is chosen now.
func (f *Form) Selected(fl Field) (int, Opt) {
	for i, o := range fl.Opts {
		if o.Value == f.Vals[fl.ID] {
			return i, o
		}
	}
	if len(fl.Opts) > 0 {
		return 0, fl.Opts[0]
	}
	return 0, Opt{}
}

// HintFor is the help text under a field: the chosen option's, else the field's.
func (f *Form) HintFor(fl Field) string {
	if fl.Kind == Choice {
		if _, o := f.Selected(fl); o.Hint != "" {
			return o.Hint
		}
	}
	return fl.Hint
}

// Step moves a choice field by d options, wrapping around, and applies what the change means.
func (f *Form) Step(fl Field, d int) {
	if fl.Kind != Choice || len(fl.Opts) == 0 {
		return
	}
	i, _ := f.Selected(fl)
	f.Set(fl.ID, fl.Opts[(i+d+len(fl.Opts))%len(fl.Opts)].Value)
}

// Set stores a value. Changing the project moves model, effort and permission to the new project's
// defaults, but only the ones you have not changed.
func (f *Form) Set(id, val string) {
	old := f.Vals[id]
	f.Vals[id] = val
	switch id {
	case "template":
		if val != "" && f.TemplateText != nil {
			f.Vals["prompt"] = f.TemplateText(val)
		}
	case "project":
		if old == val {
			return
		}
		was, _ := f.Cfg.Project(old)
		now, _ := f.Cfg.Project(val)
		move := func(key, oldDefault, newDefault string) {
			if f.Vals[key] == oldDefault && f.Vals[key] != other {
				f.Vals[key] = newDefault
			}
		}
		move("model", was.Model, now.Model)
		move("effort", was.Effort, now.Effort)
		move("permission", pick(was.Permission, "manual"), pick(now.Permission, "manual"))
		if m := f.Vals["model"]; m != "" && m != other && !contains(f.Cfg.Models, m) {
			f.Vals["model"] = ""
		}
	}
}

// Build makes the task from the values.
func (f *Form) Build() task.Task {
	v := f.Vals
	t := f.In
	t.Title, t.Prompt, t.Project = strings.TrimSpace(v["title"]), strings.TrimSpace(v["prompt"]), v["project"]
	t.Model = v["model"]
	if t.Model == other {
		t.Model = strings.TrimSpace(v["model_custom"])
	}
	t.Effort, t.Permission = v["effort"], v["permission"]
	t.AllowedTools = toolLists[v["tools"]]
	if v["tools"] == other {
		t.AllowedTools = nil
		for _, x := range strings.Split(v["tools_custom"], ",") {
			if x = strings.TrimSpace(x); x != "" {
				t.AllowedTools = append(t.AllowedTools, x)
			}
		}
	}
	t.Isolate = v["isolate"] == "yes"
	t.At, t.Schedule = "", ""
	switch v["when"] {
	case "once":
		t.At = strings.Replace(strings.TrimSpace(v["once_at"]), " ", "T", 1)
		t.Catchup = v["catchup"]
	case "repeat":
		t.Schedule = cronFor(v["repeat"], v["weekday"], v["clock"], v["cron"])
		t.Catchup = v["catchup"]
	}
	return t
}

// RunNow is true when the form asks to start a session right after saving.
func (f *Form) RunNow() bool { return f.Vals["when"] == "now" }

// Check is Validate plus the checks that only the form needs. hint may be set when err is nil.
func (f *Form) Check() (hint string, err error) {
	v := f.Vals
	switch v["when"] {
	case "once":
		if _, e := time.ParseInLocation("2006-01-02T15:04", strings.Replace(strings.TrimSpace(v["once_at"]), " ", "T", 1), time.Local); e != nil {
			return "", problem("once_at", "the date and time must look like 2026-12-14 09:00")
		}
	case "repeat":
		if v["repeat"] != "custom" {
			if _, _, ok := parseClock(v["clock"]); !ok {
				return "", problem("clock", "the time must look like 07:30")
			}
		}
	}
	if v["model"] == other && strings.TrimSpace(v["model_custom"]) == "" {
		return "", problem("model_custom", "type a model name, or pick another model")
	}
	if v["tools"] == other && strings.TrimSpace(v["tools_custom"]) == "" {
		return "", problem("tools_custom", "type the tools, or pick another choice")
	}
	return Validate(f.Cfg, f.Build())
}

// Preview is the command for the current values.
func (f *Form) Preview() string {
	t := f.Build()
	if t.ID == "" {
		t.ID = "T?" // the real id is given when the task is saved
	}
	return Preview(f.Cfg, t)
}

// Summary describes the task in plain words, one sentence per line.
func (f *Form) Summary(now time.Time) []string {
	t, v := f.Build(), f.Vals
	var out []string
	proj, _ := f.Cfg.Project(t.Project)
	out = append(out, fmt.Sprintf("Runs in %s (%s).", t.Project, proj.Path))
	model, effort := pick(t.Model, "Claude's default model"), "default effort"
	if t.Effort != "" {
		effort = label(efforts, t.Effort) + " effort"
	}
	out = append(out, fmt.Sprintf("Uses %s with %s.", model, strings.ToLower(effort)))
	for _, o := range append(append([]Opt{}, permissions...), bypass) {
		if o.Value == t.Permission {
			out = append(out, o.Label+": "+o.Hint)
		}
	}
	if len(t.AllowedTools) > 0 {
		out = append(out, "Runs without asking: "+strings.Join(t.AllowedTools, ", ")+".")
	} else {
		out = append(out, "No tool is pre-approved.")
	}
	out = append(out, map[bool]string{true: "Each session gets its own git worktree.", false: "Works in the project folder itself."}[t.Isolate])
	switch v["when"] {
	case "save":
		out = append(out, "Saved only. Press r to run it.")
	case "now":
		out = append(out, "Starts a session as soon as you save.")
	case "once":
		if at, err := time.ParseInLocation("2006-01-02T15:04", t.At, time.Local); err == nil {
			out = append(out, "Runs once on "+at.Format("Mon Jan 2 at 15:04")+".")
		}
	case "repeat":
		out = append(out, "Runs "+describeRepeat(v)+".")
		if next, err := gronx.NextTickAfter(t.Schedule, now, false); err == nil {
			out = append(out, "Next run: "+next.Format("Mon Jan 2, 15:04")+".")
		}
	}
	return out
}

func label(opts []Opt, value string) string {
	for _, o := range opts {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}

func describeRepeat(v map[string]string) string {
	switch v["repeat"] {
	case "day":
		return "every day at " + v["clock"]
	case "weekdays":
		return "every weekday at " + v["clock"]
	case "week":
		return "every " + map[string]string{"0": "Sunday", "1": "Monday", "2": "Tuesday", "3": "Wednesday", "4": "Thursday", "5": "Friday", "6": "Saturday"}[v["weekday"]] + " at " + v["clock"]
	}
	return "on the cron line " + v["cron"]
}

func parseClock(s string) (h, m int, ok bool) {
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// cronFor makes the cron line of a repeat choice.
func cronFor(repeat, weekday, clock, custom string) string {
	h, m, ok := parseClock(clock)
	if !ok && repeat != "custom" {
		return "invalid time " + clock
	}
	switch repeat {
	case "day":
		return fmt.Sprintf("%d %d * * *", m, h)
	case "weekdays":
		return fmt.Sprintf("%d %d * * 1-5", m, h)
	case "week":
		return fmt.Sprintf("%d %d * * %s", m, h, weekday)
	}
	return strings.TrimSpace(custom)
}

// parseCron is the reverse of cronFor, for the lines that the form can make.
func parseCron(line string) (repeat, weekday, clock string, ok bool) {
	p := strings.Fields(line)
	if len(p) != 5 || p[2] != "*" || p[3] != "*" {
		return "", "", "", false
	}
	var m, h int
	if _, err := fmt.Sscanf(p[0]+" "+p[1], "%d %d", &m, &h); err != nil || fmt.Sprint(m) != p[0] || fmt.Sprint(h) != p[1] || h > 23 || m > 59 {
		return "", "", "", false
	}
	clock = fmt.Sprintf("%02d:%02d", h, m)
	switch {
	case p[4] == "*":
		return "day", "1", clock, true
	case p[4] == "1-5":
		return "weekdays", "1", clock, true
	case len(p[4]) == 1 && p[4] >= "0" && p[4] <= "6":
		return "week", p[4], clock, true
	}
	return "", "", "", false
}
