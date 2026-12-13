package sched

import (
	"testing"
	"time"

	"orch/internal/task"
)

func TestDue(t *testing.T) {
	loc := time.UTC
	at := func(h, m int) time.Time { return time.Date(2026, 12, 14, h, m, 0, 0, loc) }
	line := func(tm time.Time) []task.Run { return []task.Run{{At: tm.Format(time.RFC3339)}} }
	daily := task.Task{Enabled: true, Schedule: "30 7 * * *"}
	runOnce := daily
	runOnce.Catchup = "run_once"
	weekly := task.Task{Enabled: true, Schedule: "30 7 * * 1", Catchup: "run_once"}
	off := daily
	off.Enabled = false
	once := task.Task{Enabled: true, At: "2026-12-14T09:00"}

	cases := []struct {
		name  string
		task  task.Task
		runs  []task.Run
		since time.Time
		now   time.Time
		want  bool
	}{
		{"on time, no runs", daily, nil, at(0, 0), at(7, 30), true},
		{"one minute late", daily, nil, at(0, 0), at(7, 31), true},
		{"too late for skip", daily, nil, at(0, 0), at(7, 40), false},
		{"too late for skip, run_once catches up", runOnce, nil, at(0, 0), at(11, 0), true},
		{"run_once but older than 24h", weekly, nil, at(0, 0), at(8, 0).Add(48 * time.Hour), false},
		{"already ran this tick", daily, line(at(7, 30)), at(0, 0), at(7, 31), false},
		{"skipped line counts as handled", daily, line(at(7, 30).Add(time.Second)), at(0, 0), at(7, 31), false},
		{"previous day ran, today due", daily, line(at(7, 30).Add(-24 * time.Hour)), at(0, 0), at(7, 30), true},
		{"new task does not catch up on old ticks", runOnce, nil, at(9, 0), at(9, 5), false},
		{"disabled", off, nil, at(0, 0), at(7, 30), false},
		{"once, due", once, nil, at(0, 0), at(9, 1), true},
		{"once, not yet", once, nil, at(0, 0), at(8, 59), false},
		{"once, already ran", once, line(at(9, 0).Add(time.Second)), at(0, 0), at(9, 1), false},
	}
	for _, c := range cases {
		got, err := Due(c.task, c.runs, c.since, c.now)
		if err != nil || got != c.want {
			t.Errorf("%s: got %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	bad := task.Task{Enabled: true, Schedule: "nope"}
	if _, err := Due(bad, nil, at(0, 0), at(7, 30)); err == nil {
		t.Error("bad cron must error")
	}
}
