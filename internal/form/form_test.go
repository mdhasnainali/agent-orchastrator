package form

import (
	"strings"
	"testing"

	"orch/internal/config"
	"orch/internal/task"
)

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

func TestCronFor(t *testing.T) {
	for _, c := range [][3]string{{"Every day", "07:30", "30 7 * * *"}, {"Weekdays", "9:05", "5 9 * * 1-5"},
		{"Every Monday", "00:00", "0 0 * * 1"}, {custom, "07:30", "*/5 * * * *"}} {
		if got := cronFor(c[0], c[1], "*/5 * * * *"); got != c[2] {
			t.Errorf("%s %s = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
