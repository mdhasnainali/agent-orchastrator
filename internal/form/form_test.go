package form

import (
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
	if f.Vals["model"] != other || f.Vals["model_custom"] != "my-model" || f.Vals["tools"] != "read" || f.Vals["repeat"] != "weekdays" || f.Vals["clock"] != "07:30" {
		t.Fatalf("form did not read the task: %v", f.Vals)
	}
	if f.Dirty() {
		t.Error("a fresh form is not dirty")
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
