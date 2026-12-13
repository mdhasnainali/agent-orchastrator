// Package form is the three-page prompt form (Huh) with a command preview.
package form

import (
	"charm.land/bubbles/v2/key"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/adhocore/gronx"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/task"
)

const custom = "custom…"

// Result is what the form returns.
type Result struct {
	Task   task.Task
	RunNow bool
}

var toolPresets = map[string][]string{
	"None":               {},
	"Read only":          {"Read", "Grep", "Glob"},
	"Read and edit":      {"Read", "Grep", "Glob", "Edit", "Write"},
	"Read, edit and git": {"Read", "Grep", "Glob", "Edit", "Write", "Bash(git *)"},
}

// Validate checks a task before it is saved. It returns an error or an empty hint.
func Validate(cfg config.Config, t task.Task) (hint string, err error) {
	switch {
	case strings.TrimSpace(t.Title) == "":
		return "", errors.New("title is empty")
	case strings.TrimSpace(t.Prompt) == "":
		return "", errors.New("prompt is empty")
	case strings.ContainsAny(t.Model, " \t"):
		return "", errors.New("model must not contain spaces")
	case t.Schedule != "" && !gronx.New().IsValid(t.Schedule):
		return "", fmt.Errorf("%q is not a valid cron line", t.Schedule)
	case t.Permission == "dontAsk" && len(t.AllowedTools) == 0:
		return "", errors.New("never ask with no allowed tools means Claude can do nothing")
	}
	if _, ok := cfg.Project(t.Project); !ok {
		return "", fmt.Errorf("project %q is not in config.yaml", t.Project)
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

func orDefault(v string) string {
	if v == "" {
		return "default"
	}
	return v
}

func fromDefault(v string) string {
	if v == "default" {
		return ""
	}
	return v
}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Run shows the form. Pass a task to edit it, or an empty Task for a new one.
func Run(cfg config.Config, in task.Task) (Result, error) {
	projects := cfg.ProjectNames()
	if len(projects) == 0 {
		return Result{}, fmt.Errorf("no projects in %s; add one under `projects:`", config.Path())
	}
	if in.ID == "" {
		in.Isolate, in.Enabled, in.Start, in.Catchup, in.Kind, in.Status = true, true, "new", "skip", "code", "todo"
		in.Created = time.Now().Format("2006-01-02")
		in.Project = projects[0]
	}
	proj, _ := cfg.Project(in.Project)
	title, prompt := in.Title, in.Prompt
	if names := config.Templates(); in.ID == "" && len(names) > 0 {
		choice := "(blank)"
		pick := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title("Start from a template?").
			Options(huh.NewOptions(append([]string{"(blank)"}, names...)...)...).Value(&choice)))
		if err := cancelable(pick).Run(); err != nil {
			return Result{}, err
		}
		if choice != "(blank)" {
			prompt, _ = config.Template(choice)
		}
	}
	project := in.Project
	model := orDefault(first(in.Model, proj.Model))
	customModel := ""
	if model != "default" && !has(cfg.Models, model) {
		customModel, model = model, custom
	}
	effort := orDefault(first(in.Effort, proj.Effort))
	permission := first(in.Permission, proj.Permission, "manual")
	tools := "None"
	for name, list := range toolPresets {
		if strings.Join(list, ",") == strings.Join(in.AllowedTools, ",") {
			tools = name
		}
	}
	customTools := ""
	if tools == "None" && len(in.AllowedTools) > 0 {
		tools, customTools = custom, strings.Join(in.AllowedTools, ",")
	}
	isolate, start := in.Isolate, in.Start
	when := "Save only"
	onceAt, repeat, clock, cronLine := in.At, "Every day", "07:30", in.Schedule
	if in.Schedule != "" {
		when, repeat = "Repeat", custom
	} else if in.At != "" {
		when = "Once at a date and time"
	}
	catchup := in.Catchup
	confirmed := true

	perms := []string{"manual", "acceptEdits", "auto", "dontAsk", "plan"}
	if cfg.AllowBypassPermissions {
		perms = append(perms, "bypassPermissions")
	}
	modelOpts := append(append([]string{"default"}, cfg.Models...), custom)
	toolOpts := []string{"None", "Read only", "Read and edit", "Read, edit and git", custom}

	improve, useImproved, improved := false, true, ""
	build := func() task.Task {
		t := in
		body := prompt
		if improve && useImproved && improved != "" {
			body = improved
		}
		t.Title, t.Prompt, t.Project = strings.TrimSpace(title), strings.TrimSpace(body), project
		t.Model = fromDefault(model)
		if model == custom {
			t.Model = strings.TrimSpace(customModel)
		}
		t.Effort, t.Permission, t.Isolate, t.Start, t.Catchup = fromDefault(effort), permission, isolate, start, catchup
		t.AllowedTools = toolPresets[tools]
		if tools == custom {
			t.AllowedTools = nil
			for _, x := range strings.Split(customTools, ",") {
				if x = strings.TrimSpace(x); x != "" {
					t.AllowedTools = append(t.AllowedTools, x)
				}
			}
		}
		t.At, t.Schedule = "", ""
		switch when {
		case "Once at a date and time":
			t.At = strings.TrimSpace(onceAt)
		case "Repeat":
			t.Schedule = cronFor(repeat, clock, cronLine)
		}
		return t
	}
	previewText := func() string {
		t := build()
		hint, err := Validate(cfg, t)
		text := Preview(cfg, t)
		if t.Schedule != "" {
			text += "\nSchedule: " + t.Schedule
		}
		if err != nil {
			return text + "\n\nERROR: " + err.Error() + "\nPress shift+tab to go back and fix it."
		}
		if hint != "" {
			text += "\n\nHint: " + hint
		}
		return text
	}
	// pointers: Huh re-runs the preview when any pointed value changes
	bindings := []any{&title, &prompt, &project, &model, &customModel, &effort, &permission, &tools, &customTools,
		&isolate, &start, &when, &onceAt, &repeat, &clock, &cronLine, &catchup}

	f := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Title").Description("esc cancels without saving").Value(&title).Validate(nonEmpty("title")),
			huh.NewText().Title("Prompt").Description("ctrl+e opens your editor").Lines(8).ExternalEditor(true).
				Value(&prompt).Validate(nonEmpty("prompt")),
			huh.NewConfirm().Title("Improve this prompt with Claude first?").
				Description("Uses a little of your subscription quota. You choose whether to keep the result.").Value(&improve),
		).Title("1/3  Prompt"),
		huh.NewGroup(
			huh.NewNote().Title("Improved prompt").DescriptionFunc(func() string {
				out, err := claudecli.Client{Path: cfg.ClaudePath}.Optimize(cfg.OptimizerModel, prompt)
				if err != nil {
					improved = ""
					return "Could not improve the prompt: " + err.Error() + "\nYour original prompt is kept."
				}
				improved = out
				return out
			}, &prompt),
			huh.NewConfirm().Title("Use the improved prompt?").Value(&useImproved),
		).WithHideFunc(func() bool { return !improve }),
		huh.NewGroup(
			huh.NewSelect[string]().Title("Project").Options(huh.NewOptions(projects...)...).Value(&project),
			huh.NewSelect[string]().Title("Model").Options(huh.NewOptions(modelOpts...)...).Value(&model),
			huh.NewSelect[string]().Title("Effort").Options(huh.NewOptions("default", "low", "medium", "high", "xhigh", "max")...).Value(&effort),
			huh.NewSelect[string]().Title("Permissions").Options(huh.NewOptions(perms...)...).Value(&permission),
			huh.NewSelect[string]().Title("Allowed tools").Options(huh.NewOptions(toolOpts...)...).Value(&tools),
			huh.NewConfirm().Title("Use a git worktree for each session?").Value(&isolate),
			huh.NewSelect[string]().Title("Start").Options(huh.NewOptions("new", "resume", "fork")...).Value(&start),
		).Title("2/3  How to run"),
		huh.NewGroup(
			huh.NewInput().Title("Model name").Value(&customModel),
		).WithHideFunc(func() bool { return model != custom }),
		huh.NewGroup(
			huh.NewInput().Title("Tools, comma separated").Placeholder("Read,Grep,Bash(git *)").Value(&customTools),
		).WithHideFunc(func() bool { return tools != custom }),
		huh.NewGroup(
			huh.NewSelect[string]().Title("When").
				Options(huh.NewOptions("Save only", "Run now", "Once at a date and time", "Repeat")...).Value(&when),
			huh.NewSelect[string]().Title("If the machine was off").
				Options(huh.NewOption("Skip it", "skip"), huh.NewOption("Run once when it is back", "run_once")).Value(&catchup),
		).Title("3/3  When"),
		huh.NewGroup(
			huh.NewInput().Title("Date and time").Placeholder("2026-12-14T09:00").Value(&onceAt).
				Validate(func(s string) error {
					_, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(s), time.Local)
					return err
				}),
		).WithHideFunc(func() bool { return when != "Once at a date and time" }),
		huh.NewGroup(
			huh.NewSelect[string]().Title("Repeat").
				Options(huh.NewOptions("Every day", "Weekdays", "Every Monday", custom)...).Value(&repeat),
			huh.NewInput().Title("Time (HH:MM)").Value(&clock),
			huh.NewInput().Title("Custom cron line").Placeholder("30 7 * * 1-5").Value(&cronLine),
		).WithHideFunc(func() bool { return when != "Repeat" }),
		huh.NewGroup(
			huh.NewNote().Title("Command preview").DescriptionFunc(previewText, bindings),
			huh.NewConfirm().Title("Save?").Value(&confirmed),
		),
	)
	if err := cancelable(f).Run(); err != nil {
		return Result{}, err
	}
	if !confirmed {
		return Result{}, huh.ErrUserAborted
	}
	t := build()
	if _, err := Validate(cfg, t); err != nil {
		return Result{}, err
	}
	return Result{Task: t, RunNow: when == "Run now"}, nil
}

// cancelable lets esc quit the form, like ctrl+c. Run then returns huh.ErrUserAborted.
// Huh does not list the quit key in its bottom help, so the hint rides on the next/submit keys.
func cancelable(f *huh.Form) *huh.Form {
	km := huh.NewDefaultKeyMap()
	km.Quit = key.NewBinding(key.WithKeys("ctrl+c", "esc"))
	for _, b := range []*key.Binding{
		&km.Input.Next, &km.Input.Submit, &km.Text.Next, &km.Text.Submit,
		&km.Select.Next, &km.Select.Submit, &km.Confirm.Next, &km.Confirm.Submit,
		&km.Note.Next, &km.Note.Submit,
	} {
		h := b.Help()
		b.SetHelp(h.Key, h.Desc+" • esc cancel")
	}
	return f.WithKeyMap(km)
}

func cronFor(repeat, clock, custom string) string {
	var h, m int
	if _, err := fmt.Sscanf(strings.TrimSpace(clock), "%d:%d", &h, &m); err != nil || h > 23 || m > 59 {
		return "invalid time " + clock
	}
	switch repeat {
	case "Every day":
		return fmt.Sprintf("%d %d * * *", m, h)
	case "Weekdays":
		return fmt.Sprintf("%d %d * * 1-5", m, h)
	case "Every Monday":
		return fmt.Sprintf("%d %d * * 1", m, h)
	}
	return strings.TrimSpace(custom)
}

func nonEmpty(name string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(name + " is required")
		}
		return nil
	}
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func projectPath(cfg config.Config, name string) string { p, _ := cfg.Project(name); return p.Path }
