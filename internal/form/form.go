// Package form is the logic of the task form: fields, plain-word options, checks, preview.
// The screen that draws it is in internal/tui.
package form

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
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
		return "", problem("tools", "dontAsk needs at least one allowed tool, or Claude can do nothing. Tick a tool, or pick another permission mode")
	}
	if t.Project == "" {
		if strings.TrimSpace(t.Dir) == "" {
			return "", problem("dir", "a task with no project needs a folder to work in")
		}
	} else {
		p, ok := cfg.Project(t.Project)
		if !ok {
			return "", problem("project", "project %q is not in config.yaml", t.Project)
		}
		for _, n := range t.Repos {
			if _, ok := p.Repos[n]; !ok {
				return "", problem("repos", "project %q has no repo %q", t.Project, n)
			}
		}
		if len(t.Repos) == 0 && len(p.Repos) > 1 {
			return "", problem("repos", "tick at least one repo of %s", t.Project)
		}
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
		short[i] = a
		if a == "" || strings.ContainsAny(a, " \t\n\"'{}()*$…") { // quote only what a shell would split
			short[i] = fmt.Sprintf("%q", a)
		}
	}
	dir := t.Dir
	if t.Project != "" {
		p, _ := cfg.Project(t.Project)
		names := t.RepoOrder()
		if len(names) == 0 {
			names = p.RepoNames()
		}
		if len(names) > 0 {
			dir = p.Repos[names[0]].Path
		}
	}
	return "cd " + dir + "\nclaude " + strings.Join(short, " ")
}

// Kind is how a field is edited.
type Kind int

const (
	Text   Kind = iota // one line
	Area               // many lines
	Choice             // pick one option with left and right
	Multi              // tick any of the options; the value is the ticked ones, comma separated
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
	efforts = []Opt{{"Default", "", "Claude Code uses the effort it is set to."}, {"low", "low", ""}, {"medium", "medium", ""},
		{"high", "high", ""}, {"xhigh", "xhigh", ""}, {"max", "max", ""}}
	permissions = []Opt{
		{"Default", "", "Claude Code uses the permission mode and the allowed tools from its own settings."},
		{"manual", "manual", "Claude asks before it edits a file or runs a command."},
		{"acceptEdits", "acceptEdits", "Claude edits files without asking. It still asks before other actions."},
		{"auto", "auto", "Claude's auto mode decides which actions need a check."},
		{"dontAsk", "dontAsk", "Claude never asks. An action that needs approval is refused, so list the tools it may use. Good for scheduled tasks."},
		{"plan", "plan", "Claude only makes a plan. It does not change files."},
	}
	bypass = Opt{"bypassPermissions", "bypassPermissions", "No checks at all. Only use it in a sandbox."}
	tools  = []Opt{
		{"Read", "Read", "Read a file."},
		{"Grep", "Grep", "Search inside files."},
		{"Glob", "Glob", "Find files by name."},
		{"Edit", "Edit", "Change part of a file."},
		{"Write", "Write", "Create a file or replace one."},
		{"Bash(git *)", "Bash(git *)", "Run git commands, and nothing else."},
		{"WebFetch", "WebFetch", "Fetch a web page."},
	}
	defaultTools = []string{"Read", "Grep", "Glob"}
	whens        = []Opt{{"Save only", "save", "Run it later with r."}, {"Run now", "now", "Starts a session as soon as you save."},
		{"Once", "once", "Runs one time at the date and time you give."}, {"Repeat", "repeat", "Runs again and again on a schedule."}}
	repeats  = []Opt{{"Every day", "day", ""}, {"Weekdays", "weekdays", "Monday to Friday."}, {"Every week", "week", ""}, {"Custom cron", "custom", "A cron line: minute hour day month weekday."}}
	weekdays = []Opt{{"Mon", "1", ""}, {"Tue", "2", ""}, {"Wed", "3", ""}, {"Thu", "4", ""}, {"Fri", "5", ""}, {"Sat", "6", ""}, {"Sun", "0", ""}}
	catchups = []Opt{{"Skip it", "skip", "A run that was missed is not made up."}, {"Run once when back", "run_once", "One run starts when the machine is on again."}}
	yesNo    = []Opt{
		{"Yes", "yes", "Claude makes a git worktree for this task: its own copy of the project, on its own branch. Your files stay untouched. When it is done, review the branch and merge it yourself."},
		{"No", "no", "Claude works in the project folder itself and may change your files."},
	}
)

var modelID = regexp.MustCompile(`^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?$`)

// ModelLabel is the name of a model with its version: claude-opus-5-5 is "Opus 5.5". An alias such as
// opus always means the newest model of that family, so it is shown as "opus (latest)".
func ModelLabel(id string) string {
	if m := modelID.FindStringSubmatch(id); m != nil {
		name := strings.ToUpper(m[1][:1]) + m[1][1:] + " " + m[2]
		if m[3] != "" {
			name += "." + m[3]
		}
		return name
	}
	if isAlias(id) {
		return strings.ToUpper(id[:1]) + id[1:] + " (latest)"
	}
	return id
}

// family is the model family of a model name or alias: claude-opus-5-5 and opus are both "opus".
func family(id string) string {
	if isAlias(id) {
		return id
	}
	if m := modelID.FindStringSubmatch(id); m != nil {
		return m[1]
	}
	return ""
}

// versionLabel is what is left of a model name after the family: "5.5", or "latest" for an alias.
func versionLabel(id string) string {
	if isAlias(id) {
		return "latest"
	}
	if m := modelID.FindStringSubmatch(id); m != nil {
		if m[3] != "" {
			return m[2] + "." + m[3]
		}
		return m[2]
	}
	return id
}

func isAlias(id string) bool { return id == "fable" || id == "opus" || id == "sonnet" || id == "haiku" }

// Form holds the values of the fields. The screen reads Fields and writes Vals.
type Form struct {
	Cfg          config.Config
	In           task.Task
	Vals         map[string]string // field id -> text, or the value of the chosen option
	Templates    []string          // template names; offered for new tasks only
	TemplateText func(name string) string
	start        map[string]string
	alias        string // an alias in use (for example haiku) that is not in the models list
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
	v["repos"], v["dir"], v["lead"] = strings.Join(in.Repos, ","), in.Dir, in.Lead
	v["model"], v["effort"] = pick(in.Model, proj.Model), pick(in.Effort, proj.Effort)
	if in.ID != "" {
		v["model"], v["effort"] = in.Model, in.Effort
	}
	if m := v["model"]; isAlias(m) && !contains(cfg.Models, m) {
		f.alias = m
	} else if m != "" && !contains(cfg.Models, m) {
		v["model_custom"], v["model"] = m, other
	}
	v["permission"] = pick(in.Permission, proj.Permission)
	picked, extra := defaultTools, []string(nil)
	if in.ID != "" || len(in.AllowedTools) > 0 {
		picked = nil
		for _, t := range in.AllowedTools {
			if optIndex(tools, t) >= 0 {
				picked = append(picked, t)
			} else {
				extra = append(extra, t)
			}
		}
	}
	v["tools"], v["tools_extra"] = orderPicked(picked), strings.Join(extra, ", ")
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

func optIndex(opts []Opt, value string) int {
	for i, o := range opts {
		if o.Value == value {
			return i
		}
	}
	return -1
}

// orderPicked joins the ticked options in the order of the tools list.
func orderPicked(picked []string) string {
	var out []string
	for _, o := range tools {
		if contains(picked, o.Value) {
			out = append(out, o.Value)
		}
	}
	return strings.Join(out, ",")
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

// firstOf is the first model of a family: its alias if the list has one.
func (f *Form) firstOf(fam string) string {
	first := ""
	for _, m := range f.models() {
		if family(m) == fam {
			if isAlias(m) {
				return m
			}
			first = pick(first, m)
		}
	}
	return first
}

// models is the models list, plus an alias that a task already uses.
func (f *Form) models() []string {
	if f.alias != "" {
		return append(append([]string{}, f.Cfg.Models...), f.alias)
	}
	return f.Cfg.Models
}

// currentFamily is the family of the chosen model: "" for Default, other for Other…
func (f *Form) currentFamily() string {
	if m := f.Vals["model"]; m == "" || m == other {
		return m
	} else if fam := family(m); fam != "" {
		return fam
	}
	return other
}

func (f *Form) familyOpts() []Opt {
	out := []Opt{{"Default", "", "Claude Code uses the model it is set to."}}
	seen := map[string]bool{}
	for _, m := range f.models() {
		if fam := family(m); fam != "" && !seen[fam] {
			seen[fam] = true
			out = append(out, Opt{strings.ToUpper(fam[:1]) + fam[1:], fam, "Pick the version on the next line."})
		}
	}
	return append(out, Opt{"Other…", other, "Type any model name or alias."})
}

func (f *Form) versionOpts() []Opt {
	var out []Opt
	fam := f.currentFamily()
	for _, m := range f.models() {
		if family(m) != fam {
			continue
		}
		hint := "Sent as --model " + m + "."
		if isAlias(m) {
			hint = "Sent as --model " + m + ": always the newest " + fam + ", so it changes when a new version comes out."
		}
		out = append(out, Opt{versionLabel(m), m, hint})
	}
	return out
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
	projects := []Opt{{"No project", "", "The task works in the folder you type below."}}
	for _, n := range f.Cfg.ProjectNames() {
		p, _ := f.Cfg.Project(n)
		names, hint := p.RepoNames(), "This project has no repo yet."
		switch {
		case len(names) == 1:
			hint = "Runs in " + p.Repos[names[0]].Path + "."
		case len(names) > 1:
			hint = fmt.Sprintf("%d repos: %s. Tick the ones this task needs below.", len(names), strings.Join(names, ", "))
		}
		projects = append(projects, Opt{n, n, hint + " New tasks take its model, effort and permission."})
	}
	perms := append([]Opt{}, permissions...)
	if f.Cfg.AllowBypassPermissions {
		perms = append(perms, bypass)
	}
	add(Field{ID: "project", Label: "Project", Kind: Choice, Opts: projects})
	if v["project"] == "" {
		add(Field{ID: "dir", Label: "Folder", Kind: Text, Placeholder: "/home/you/notes", Hint: "The session starts in this folder."})
	} else if p, _ := f.Cfg.Project(v["project"]); len(p.Repos) > 1 {
		var repos []Opt
		for _, n := range p.RepoNames() {
			repos = append(repos, Opt{n, n, p.Repos[n].Path})
		}
		add(Field{ID: "repos", Label: "Repos", Kind: Multi, Opts: repos, Hint: "One session for each ticked repo, each in its own folder."})
		if on := f.tickedRepos(); len(on) > 1 {
			var leads []Opt
			for _, n := range on {
				leads = append(leads, Opt{n, n, ""})
			}
			add(Field{ID: "lead", Label: "Prompt to", Kind: Choice, Opts: leads,
				Hint: "This repo's session gets the prompt. The other sessions wait for its message, then the sessions talk to each other."})
		}
	}
	add(Field{ID: "model_family", Label: "Model", Kind: Choice, Opts: f.familyOpts()})
	if vs := f.versionOpts(); len(vs) > 0 {
		add(Field{ID: "model", Label: "Version", Kind: Choice, Opts: vs})
	}
	if v["model"] == other {
		add(Field{ID: "model_custom", Label: "Model name", Kind: Text, Placeholder: "for example claude-sonnet-5-5"})
	}
	add(Field{ID: "effort", Label: "Effort", Kind: Choice, Opts: efforts, Hint: "Higher is slower and uses more of your limit."})
	add(Field{ID: "permission", Label: "Permission", Kind: Choice, Opts: perms, Hint: "The permission mode, passed to claude --permission-mode."})
	if v["permission"] != "" { // Default leaves the tools to Claude Code's own settings
		add(Field{ID: "tools", Label: "Allowed tools", Kind: Multi, Opts: tools,
			Hint: "Tools Claude may use without asking. Same names as claude --allowedTools."})
		add(Field{ID: "tools_extra", Label: "More tools", Kind: Text, Placeholder: "Bash(npm test), WebFetch",
			Hint: "Other tool names or patterns, separated by commas."})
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
	cur := f.Vals[fl.ID]
	if fl.ID == "model_family" {
		cur = f.currentFamily()
	}
	for i, o := range fl.Opts {
		if o.Value == cur {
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

// tickedRepos lists the ticked repos of the project, in the project's order.
func (f *Form) tickedRepos() []string {
	p, _ := f.Cfg.Project(f.Vals["project"])
	on := f.Ticked("repos")
	var out []string
	for _, n := range p.RepoNames() {
		if on[n] {
			out = append(out, n)
		}
	}
	return out
}

// Ticked tells which options of a Multi field are ticked.
func (f *Form) Ticked(id string) map[string]bool {
	out := map[string]bool{}
	for _, x := range strings.Split(f.Vals[id], ",") {
		if x = strings.TrimSpace(x); x != "" {
			out[x] = true
		}
	}
	return out
}

// Toggle ticks or unticks option i of a Multi field.
func (f *Form) Toggle(fl Field, i int) {
	if fl.Kind != Multi || i < 0 || i >= len(fl.Opts) {
		return
	}
	on := f.Ticked(fl.ID)
	on[fl.Opts[i].Value] = !on[fl.Opts[i].Value]
	var out []string
	for _, o := range fl.Opts {
		if on[o.Value] {
			out = append(out, o.Value)
		}
	}
	f.Vals[fl.ID] = strings.Join(out, ",")
}

// Set stores a value. Changing the project moves model, effort and permission to the new project's
// defaults, but only the ones you have not changed.
// Choosing a template loads its text only while the prompt is empty or still the text of the old template.
// yours reports whether the prompt holds text you wrote: not empty, and not the text of template name.
func (f *Form) yours(name string) bool {
	p := strings.TrimSpace(f.Vals["prompt"])
	return p != "" && p != strings.TrimSpace(f.templateText(name))
}

// Yours reports whether choosing another template would replace text you wrote.
func (f *Form) Yours(name string) bool { return f.yours(name) }

func (f *Form) templateText(name string) string {
	if name == "" || f.TemplateText == nil {
		return ""
	}
	return f.TemplateText(name)
}

// LoadTemplate puts the text of the chosen template in the prompt; Blank empties it.
func (f *Form) LoadTemplate() { f.Vals["prompt"] = f.templateText(f.Vals["template"]) }

func (f *Form) Set(id, val string) {
	old := f.Vals[id]
	if id != "model_family" {
		f.Vals[id] = val
	}
	switch id {
	case "model_family":
		switch val {
		case "", other:
			f.Vals["model"] = val
		default:
			f.Vals["model"] = f.firstOf(val)
		}
	case "template":
		if !f.yours(old) { // your own text is never replaced here: the app asks first (LoadTemplate)
			f.LoadTemplate()
		}
	case "project":
		if old == val {
			return
		}
		f.Vals["repos"] = ""
		was, _ := f.Cfg.Project(old)
		now, _ := f.Cfg.Project(val)
		move := func(key, oldDefault, newDefault string) {
			if f.Vals[key] == oldDefault && f.Vals[key] != other {
				f.Vals[key] = newDefault
			}
		}
		move("model", was.Model, now.Model)
		move("effort", was.Effort, now.Effort)
		move("permission", was.Permission, now.Permission)
		if m := f.Vals["model"]; m != "" && m != other && m != f.alias && !contains(f.Cfg.Models, m) {
			f.Vals["model"] = ""
		}
	}
}

// Build makes the task from the values.
func (f *Form) Build() task.Task {
	v := f.Vals
	t := f.In
	t.Title, t.Prompt, t.Project = strings.TrimSpace(v["title"]), strings.TrimSpace(v["prompt"]), v["project"]
	t.Repos, t.Dir = nil, ""
	if t.Project == "" {
		t.Dir = strings.TrimSpace(v["dir"])
	} else {
		for r := range f.Ticked("repos") {
			t.Repos = append(t.Repos, r)
		}
		sort.Strings(t.Repos)
	}
	t.Lead = ""
	if on := f.tickedRepos(); len(on) > 1 && slices.Contains(on, v["lead"]) {
		t.Lead = v["lead"]
	}
	t.Model = v["model"]
	if t.Model == other {
		t.Model = strings.TrimSpace(v["model_custom"])
	}
	t.Effort, t.Permission = v["effort"], v["permission"]
	t.AllowedTools = nil
	seen := map[string]bool{}
	list := append(strings.Split(v["tools"], ","), strings.Split(v["tools_extra"], ",")...)
	if t.Permission == "" {
		list = nil
	}
	for _, x := range list {
		if x = strings.TrimSpace(x); x != "" && !seen[x] {
			seen[x] = true
			t.AllowedTools = append(t.AllowedTools, x)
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
		at, e := time.ParseInLocation("2006-01-02T15:04", strings.Replace(strings.TrimSpace(v["once_at"]), " ", "T", 1), time.Local)
		if e != nil {
			return "", problem("once_at", "the date and time must look like 2026-12-14 09:00")
		}
		// a time already saved may be past (the task ran); a new or changed one must still come
		if at.Format("2006-01-02T15:04") != f.In.At && !at.After(time.Now()) {
			return "", problem("once_at", "%s has passed, so it would never run. Pick a later time, or Run now", at.Format("2006-01-02 15:04"))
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
	switch {
	case t.Project == "":
		out = append(out, fmt.Sprintf("Runs in %s, with no project.", t.Dir))
	case len(t.Repos) > 1:
		out = append(out, fmt.Sprintf("Runs in %s: %d sessions, one per repo (%s). %s leads.", t.Project, len(t.Repos), strings.Join(t.Repos, ", "), t.Repos[0]))
	default:
		proj, _ := f.Cfg.Project(t.Project)
		names := t.Repos
		if len(names) == 0 {
			names = proj.RepoNames()
		}
		if len(names) == 1 {
			out = append(out, fmt.Sprintf("Runs in %s (%s).", t.Project, proj.Repos[names[0]].Path))
		} else {
			out = append(out, fmt.Sprintf("Runs in %s. No repo is ticked yet.", t.Project))
		}
	}
	switch {
	case t.Model == "":
		out = append(out, "Model: Claude Code's default.")
	case ModelLabel(t.Model) == t.Model:
		out = append(out, "Model: "+t.Model+".")
	default:
		out = append(out, "Model: "+ModelLabel(t.Model)+" ("+t.Model+").")
	}
	out = append(out, "Effort: "+pick(t.Effort, "Claude Code's default")+".")
	for _, o := range append(append([]Opt{}, permissions...), bypass) {
		if o.Value == t.Permission && o.Value != "" {
			out = append(out, "Permission mode "+o.Label+": "+o.Hint)
		}
	}
	switch {
	case t.Permission == "":
		out = append(out, "Permission mode and allowed tools: Claude Code's own settings.")
	case len(t.AllowedTools) > 0:
		out = append(out, "Allowed without asking: "+strings.Join(t.AllowedTools, ", ")+".")
	default:
		out = append(out, "No tool is allowed in advance.")
	}
	out = append(out, map[bool]string{true: "Works in its own git worktree, on its own branch. Review and merge the branch when it is done.", false: "Works in the project folder itself."}[t.Isolate])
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
