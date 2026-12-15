package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// "o" or "enter" in the month view opens Tasks with only the tasks that have a run on the selected day; esc goes back.
func TestCalendarDayTasks(t *testing.T) {
	for _, key := range []string{"o", "enter"} {
		t.Run(key, func(t *testing.T) { checkDayTasks(t, key) })
	}
}

func checkDayTasks(t *testing.T, key string) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	all := len(a.visibleTasks())
	press(a, "4", key)
	if a.tab != tabTasks || a.taskDay.IsZero() {
		t.Fatalf("tab=%d taskDay=%v, want Tasks tab with a day", a.tab, a.taskDay)
	}
	day := a.dayTaskIDs()
	if got := len(a.visibleTasks()); got != len(day) || got >= all {
		t.Errorf("visible=%d dayIDs=%d all=%d: want only the day's tasks", got, len(day), all)
	}
	press(a, "esc")
	if a.tab != tabCalendar || !a.taskDay.IsZero() || len(a.visibleTasks()) != all {
		t.Errorf("esc: tab=%d, day filter left on", a.tab)
	}
}
