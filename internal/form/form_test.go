package form

import (
	"errors"
	"strings"
	"testing"
	"time"

	"orch/internal/config"
	"orch/internal/task"
)

var testCfg = config.Config{
	Models: []string{"opus", "sonnet"},
	Projects: map[string]config.Project{
		"api":   {Path: "/x/api", Model: "sonnet", Effort: "high", Permission: "acceptEdits"},
		"infra": {Path: "/x/infra", Model: "opus", Permission: "plan"},
	},
}

func TestValidate(t *testing.T) {
	cfg := config.Config{Projects: map[string]config.Project{"p": {Path: "/x"}}}
	ok := task.Task{Title: "a", Prompt: "b", Project: "p", Permission: "dontAsk", AllowedTools: []string{"Read"}}
	if _, err := Validate(cfg, ok); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*task.Task){
		"title":   func(x *task.Task) { x.Title = " " },
		"prompt":  func(x *task.Task) { x.Prompt = "" },
		"spaces":  func(x *task.Task) { x.Model = "a b" },
		"cron":    func(x *task.Task) { x.Schedule = "nope" },
		"nothing": func(x *task.Task) { x.AllowedTools = nil },
		"project": func(x *task.Task) { x.Project = "zzz" },
	}
	for name, mutate := range cases {
		bad := ok
		mutate(&bad)
		if _, err := Validate(cfg, bad); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	sched := ok
	sched.Permission, sched.Schedule = "acceptEdits", "30 7 * * *"
	if hint, err := Validate(cfg, sched); err != nil || !strings.Contains(hint, "Needs you") {
		t.Errorf("hint = %q err = %v", hint, err)
	}
}

func TestCronRoundTrip(t *testing.T) {
	for _, c := range []struct{ repeat, day, clock, line string }{
		{"day", "1", "07:30", "30 7 * * *"}, {"weekdays", "1", "09:05", "5 9 * * 1-5"},
		{"week", "0", "00:00", "0 0 * * 0"}, {"week", "3", "18:45", "45 18 * * 3"},
	} {
		if got := cronFor(c.repeat, c.day, c.clock, ""); got != c.line {
			t.Errorf("cronFor(%s) = %q, want %q", c.repeat, got, c.line)
		}
		r, d, cl, ok := parseCron(c.line)
		if !ok || r != c.repeat || cl != c.clock || (c.repeat == "week" && d != c.day) {
			t.Errorf("parseCron(%q) = %s %s %s %v", c.line, r, d, cl, ok)
		}
	}
	for _, line := range []string{"*/5 * * * *", "30 7 1 * *", "30 7 * * 1,3", "0 0 * * 7"} {
		if _, _, _, ok := parseCron(line); ok {
			t.Errorf("parseCron(%q) should not match: the form cannot show it", line)
		}
	}
	if got := cronFor("custom", "", "", " */5 * * * * "); got != "*/5 * * * *" {
		t.Errorf("custom = %q", got)
	}
}

func TestNewTaskDefaultsAndBuild(t *testing.T) {
	f := New(testCfg, task.Task{}, nil)
	if f.Vals["project"] != "api" || f.Vals["model"] != "sonnet" || f.Vals["effort"] != "high" || f.Vals["permission"] != "acceptEdits" {
		t.Fatalf("defaults come from the first project: %v", f.Vals)
	}
	f.Set("title", "  Fix it ")
	f.Set("prompt", "Do the thing")
	f.Set("when", "repeat")
	f.Set("repeat", "weekdays")
	f.Set("clock", "7:05")
	got := f.Build()
	if got.Title != "Fix it" || got.Schedule != "5 7 * * 1-5" || got.Model != "sonnet" || !got.Isolate || !got.Enabled || got.Start != "new" {
		t.Errorf("built %+v", got)
	}
	if _, err := f.Check(); err != nil {
		t.Errorf("check: %v", err)
	}
	f.Set("clock", "25:99")
	if _, err := f.Check(); err == nil {
		t.Error("a bad time must fail the check")
	}
}

func TestEditKeepsWhatYouDidNotTouch(t *testing.T) {
	in := task.Task{ID: "T3", Title: "Old", Prompt: "p", Project: "infra", Model: "my-model", Effort: "", Permission: "dontAsk",
		AllowedTools: []string{"Read", "Grep", "Glob"}, Isolate: false, Schedule: "30 7 * * 1-5", Catchup: "run_once", Enabled: true, Created: "2026-01-02"}
	f := New(testCfg, in, nil)
	if f.Vals["model"] != other || f.Vals["model_custom"] != "my-model" || f.Vals["tools"] != "Read,Grep,Glob" || f.Vals["tools_extra"] != "" || f.Vals["repeat"] != "weekdays" || f.Vals["clock"] != "07:30" {
		t.Fatalf("form did not read the task: %v", f.Vals)
	}
	if f.Dirty() {
		t.Error("a fresh form is not dirty")
	}
	if got := f.Build().AllowedTools; strings.Join(got, ",") != "Read,Grep,Glob" {
		t.Errorf("tools changed: %v", got)
	}
	out := f.Build()
	if out.ID != "T3" || out.Created != "2026-01-02" || out.Model != "my-model" || out.Schedule != in.Schedule || out.Catchup != "run_once" || out.Isolate {
		t.Errorf("round trip changed the task: %+v", out)
	}
	f.Set("title", "New")
	if !f.Dirty() {
		t.Error("a change must make the form dirty")
	}
}

func TestProjectChangeMovesOnlyUntouchedDefaults(t *testing.T) {
	f := New(testCfg, task.Task{}, nil)
	f.Set("effort", "max") // the user chose this one
	f.Set("project", "infra")
	if f.Vals["model"] != "opus" || f.Vals["permission"] != "plan" {
		t.Errorf("untouched fields follow the project: %v", f.Vals)
	}
	if f.Vals["effort"] != "max" {
		t.Errorf("a field the user changed must stay: %v", f.Vals["effort"])
	}
}

func TestTemplateFillsPromptAndHiddenFieldsAppear(t *testing.T) {
	f := New(testCfg, task.Task{}, []string{"brief"})
	f.TemplateText = func(string) string { return "Make a brief" }
	f.Set("template", "brief")
	if f.Vals["prompt"] != "Make a brief" {
		t.Errorf("prompt = %q", f.Vals["prompt"])
	}
	has := func(id string) bool {
		for _, fl := range f.Fields() {
			if fl.ID == id {
				return true
			}
		}
		return false
	}
	if has("clock") || has("once_at") || has("catchup") || has("model_custom") {
		t.Error("fields for a schedule must be hidden until you pick one")
	}
	f.Set("when", "once")
	f.Set("model", other)
	if !has("once_at") || !has("catchup") || !has("model_custom") || has("clock") {
		t.Error("choosing Once and Other must show their fields")
	}
	if has("template") == false {
		t.Error("new tasks show the template row")
	}
	if g := New(testCfg, task.Task{ID: "T1", Project: "api"}, []string{"brief"}); func() bool {
		for _, fl := range g.Fields() {
			if fl.ID == "template" {
				return true
			}
		}
		return false
	}() {
		t.Error("edit must not show the template row")
	}
}

func TestSummaryMentionsNextRun(t *testing.T) {
	f := New(testCfg, task.Task{}, nil)
	f.Set("when", "repeat")
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local) // a Sunday
	sum := strings.Join(f.Summary(now), "\n")
	if !strings.Contains(sum, "every day at 07:30") || !strings.Contains(sum, "Next run: Mon Dec 14, 07:30") {
		t.Errorf("summary:\n%s", sum)
	}
}

func TestModelLabelShowsTheVersion(t *testing.T) {
	for id, want := range map[string]string{
		"claude-opus-5-5": "Opus 5.5", "claude-fable-5-2": "Fable 5.2", "claude-haiku-5-5": "Haiku 5.5",
		"claude-sonnet-4-5-20250929": "Sonnet 4.5", "claude-opus-4-20250514": "Opus 4", "claude-opus-4-8": "Opus 4.8",
		"opus": "Opus (latest)", "my-own-model": "my-own-model",
	} {
		if got := ModelLabel(id); got != want {
			t.Errorf("ModelLabel(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestModelIsAFamilyPlusAVersion(t *testing.T) {
	cfg := testCfg
	cfg.Models = []string{"opus", "sonnet", "claude-opus-5-5", "claude-opus-4-8", "claude-sonnet-5-5"}
	cfg.Projects = map[string]config.Project{"p": {Path: "/x", Model: "haiku"}}
	f := New(cfg, task.Task{}, nil)
	opts := func(id string) string {
		for _, fl := range f.Fields() {
			if fl.ID == id {
				var l []string
				for _, o := range fl.Opts {
					l = append(l, o.Label)
				}
				return strings.Join(l, "|")
			}
		}
		return ""
	}
	// haiku is an alias in use but not in the list: it is kept, as a family of its own.
	if got := opts("model_family"); got != "Default|Opus|Sonnet|Haiku|Other…" {
		t.Errorf("families = %s", got)
	}
	if f.Vals["model"] != "haiku" || opts("model") != "latest" || f.Build().Model != "haiku" {
		t.Errorf("alias in use: model=%q versions=%q", f.Vals["model"], opts("model"))
	}
	var fam Field
	for _, fl := range f.Fields() {
		if fl.ID == "model_family" {
			fam = fl
		}
	}
	f.Set("model_family", "opus")
	if f.Vals["model"] != "opus" || opts("model") != "latest|5.5|4.8" {
		t.Errorf("choosing a family picks its alias: model=%q versions=%q", f.Vals["model"], opts("model"))
	}
	f.Set("model", "claude-opus-4-8")
	if f.Build().Model != "claude-opus-4-8" {
		t.Error("a pinned version must be kept")
	}
	if i, o := f.Selected(fam); o.Value != "opus" || i != 1 {
		t.Errorf("family selected = %d %+v", i, o)
	}
	f.Set("model_family", "sonnet")
	f.Set("model_family", "")
	if f.Build().Model != "" || opts("model") != "" {
		t.Error("Default has no version line")
	}
	f.Set("model_family", other)
	f.Set("model_custom", "my-model")
	if f.Build().Model != "my-model" {
		t.Errorf("Other uses the typed name: %q", f.Build().Model)
	}
}

func TestToolsAreTickedAndExtrasKept(t *testing.T) {
	in := task.Task{ID: "T1", Title: "a", Prompt: "b", Project: "api", AllowedTools: []string{"Edit", "Bash(npm test)", "Read"}, Isolate: true}
	f := New(testCfg, in, nil)
	if f.Vals["tools"] != "Read,Edit" || f.Vals["tools_extra"] != "Bash(npm test)" {
		t.Fatalf("tools=%q extra=%q", f.Vals["tools"], f.Vals["tools_extra"])
	}
	var tools Field
	for _, fl := range f.Fields() {
		if fl.ID == "tools" {
			tools = fl
		}
	}
	f.Toggle(tools, 0) // untick Read
	f.Toggle(tools, 5) // tick Bash(git *)
	f.Set("tools_extra", "WebFetch, Edit , ")
	if got := strings.Join(f.Build().AllowedTools, "|"); got != "Edit|Bash(git *)|WebFetch" {
		t.Errorf("tools = %s", got)
	}
	n := New(testCfg, task.Task{}, nil)
	if got := strings.Join(n.Build().AllowedTools, ","); got != "Read,Grep,Glob" {
		t.Errorf("a new task starts with the read tools: %s", got)
	}
}

func TestDefaultPermissionHidesAndDropsTools(t *testing.T) {
	cfg := testCfg
	cfg.Projects = map[string]config.Project{"p": {Path: "/x"}}
	f := New(cfg, task.Task{}, nil)
	has := func() bool {
		for _, fl := range f.Fields() {
			if fl.ID == "tools" || fl.ID == "tools_extra" {
				return true
			}
		}
		return false
	}
	if f.Vals["permission"] != "" || has() {
		t.Fatalf("no project setting means Default, with no tool fields: %q", f.Vals["permission"])
	}
	f.Set("title", "a")
	f.Set("prompt", "b")
	if got := f.Build(); got.Permission != "" || len(got.AllowedTools) != 0 {
		t.Errorf("Default passes no permission and no tools: %+v", got)
	}
	f.Set("permission", "acceptEdits")
	if !has() || strings.Join(f.Build().AllowedTools, ",") != "Read,Grep,Glob" {
		t.Errorf("a chosen mode shows the tools again: %v", f.Build().AllowedTools)
	}
	if args := Preview(cfg, f.Build()); !strings.Contains(args, "--permission-mode") {
		t.Errorf("preview: %s", args)
	}
	f.Set("permission", "")
	if args := Preview(cfg, f.Build()); strings.Contains(args, "--permission-mode") || strings.Contains(args, "--allowedTools") {
		t.Errorf("Default must pass neither flag: %s", args)
	}
	if sum := strings.Join(f.Summary(time.Now()), "\n"); !strings.Contains(sum, "Claude Code's own settings") {
		t.Errorf("summary: %s", sum)
	}
}

func TestProjectOptionalAndRepos(t *testing.T) {
	cfg := config.Config{Projects: map[string]config.Project{
		"abc": {Repos: map[string]config.Repo{"be": {Path: "/x/be"}, "fe": {Path: "/x/fe", Prefix: "fe"}}},
		"one": {Path: "/x/one"},
	}}
	base := task.Task{Title: "t", Prompt: "p"}
	cases := map[string]struct {
		mod   func(*task.Task)
		field string // "" means valid
	}{
		"no project needs a folder":   {func(t *task.Task) {}, "dir"},
		"no project with a folder":    {func(t *task.Task) { t.Dir = "/tmp" }, ""},
		"two repos need a pick":       {func(t *task.Task) { t.Project = "abc" }, "repos"},
		"unknown repo":                {func(t *task.Task) { t.Project, t.Repos = "abc", []string{"zz"} }, "repos"},
		"two repos picked":            {func(t *task.Task) { t.Project, t.Repos = "abc", []string{"be", "fe"} }, ""},
		"one repo project needs none": {func(t *task.Task) { t.Project = "one" }, ""},
	}
	for name, c := range cases {
		tk := base
		c.mod(&tk)
		_, err := Validate(cfg, tk)
		var p *Problem
		switch {
		case c.field == "" && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case c.field != "" && (!errors.As(err, &p) || p.Field != c.field):
			t.Errorf("%s: error = %v, want a problem on %q", name, err, c.field)
		}
	}
}

func TestFormShowsReposAndFolder(t *testing.T) {
	cfg := config.Config{Projects: map[string]config.Project{
		"abc": {Repos: map[string]config.Repo{"be": {Path: "/x/be"}, "fe": {Path: "/x/fe"}}},
	}}
	f := New(cfg, task.Task{}, nil)
	has := func(id string) bool {
		for _, fl := range f.Fields() {
			if fl.ID == id {
				return true
			}
		}
		return false
	}
	if !has("repos") || has("dir") {
		t.Fatal("project abc: want the repos field and no folder field")
	}
	fl := Field{ID: "repos", Kind: Multi, Opts: []Opt{{Value: "be"}, {Value: "fe"}}}
	f.Toggle(fl, 1)
	f.Toggle(fl, 0)
	if got := f.Build().Repos; len(got) != 2 || got[0] != "be" {
		t.Errorf("Repos = %v, want [be fe]", got)
	}
	// Two repos: "Prompt to" picks the session that gets the prompt. Unticking it falls back to the first repo.
	if !has("lead") || f.Build().Lead != "" {
		t.Fatal("two ticked repos: want the Prompt to field, with no lead saved until you pick one")
	}
	f.Set("lead", "fe")
	if tk := f.Build(); tk.Lead != "fe" || !strings.HasPrefix(Preview(cfg, tk), "cd /x/fe\n") {
		t.Errorf("lead = %q, preview starts %q", tk.Lead, strings.SplitN(Preview(cfg, tk), "\n", 2)[0])
	}
	f.Toggle(fl, 1)
	if has("lead") || f.Build().Lead != "" {
		t.Error("one repo: no Prompt to field, and no lead")
	}
	f.Set("project", "")
	if has("repos") || !has("dir") {
		t.Error("no project: want the folder field and no repos field")
	}
	f.Set("dir", " /tmp/notes ")
	if tk := f.Build(); tk.Dir != "/tmp/notes" || tk.Repos != nil {
		t.Errorf("Build = dir %q repos %v", tk.Dir, tk.Repos)
	}
}

// A new Once time in the past is refused; a saved one that already passed can stay while you edit other fields.
func TestOncePastRefused(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format("2006-01-02 15:04")
	f := New(testCfg, task.Task{}, nil)
	f.Vals["title"], f.Vals["prompt"], f.Vals["when"], f.Vals["once_at"] = "T", "p", "once", past
	if _, err := f.Check(); err == nil || !strings.Contains(err.Error(), "has passed") {
		t.Fatalf("a past time must be refused, err = %v", err)
	}
	f.Vals["once_at"] = time.Now().Add(time.Hour).Format("2006-01-02 15:04")
	if _, err := f.Check(); err != nil && strings.Contains(err.Error(), "has passed") {
		t.Fatalf("a later time is fine: %v", err)
	}
	old := New(testCfg, task.Task{ID: "T1", Title: "T", Prompt: "p", At: strings.Replace(past, " ", "T", 1)}, nil)
	if _, err := old.Check(); err != nil && strings.Contains(err.Error(), "has passed") {
		t.Fatalf("an unchanged saved time must not block an edit: %v", err)
	}
}
