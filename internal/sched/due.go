// Package sched decides which scheduled tasks are due, and runs them (the daemon).
package sched

import (
	"time"

	"github.com/adhocore/gronx"

	"orch/internal/task"
)

const (
	skipWindow    = 2 * time.Minute
	catchupWindow = 24 * time.Hour
)

// LastRun is the time of the newest line of a runs file. A skipped line counts.
func LastRun(runs []task.Run) time.Time {
	var last time.Time
	for _, r := range runs {
		if t, err := time.Parse(time.RFC3339, r.At); err == nil && t.After(last) {
			last = t
		}
	}
	return last
}

// Due says whether the task should start now. There is no stored "next run":
// it comes from the schedule, the runs file and the clock.
// since is used when the runs file is empty (the task file's modification time),
// so a new task does not catch up on ticks from before it existed.
func Due(t task.Task, runs []task.Run, since, now time.Time) (bool, error) {
	if !t.Enabled {
		return false, nil
	}
	last := LastRun(runs)
	if last.IsZero() {
		last = since
	}
	window := skipWindow
	if t.Catchup == "run_once" {
		window = catchupWindow
	}
	if t.At != "" {
		at, err := time.ParseInLocation("2006-01-02T15:04", t.At, now.Location())
		if err != nil {
			return false, err
		}
		return !at.After(now) && now.Sub(at) <= window && !LastRun(runs).After(at), nil
	}
	if t.Schedule == "" {
		return false, nil
	}
	tick, err := gronx.PrevTickBefore(t.Schedule, now.Add(time.Second), false)
	if err != nil {
		return false, err
	}
	return tick.After(last) && now.Sub(tick) <= window, nil
}
