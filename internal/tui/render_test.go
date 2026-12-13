package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var sizes = [][2]int{{60, 16}, {80, 24}, {100, 30}, {140, 40}}

// Every screen must fill exactly w×h at every size, with no line wider than w.
func TestScreensFitAllSizes(t *testing.T) {
	flows := map[string][]string{
		"home": {}, "home-down": {"down", "down", "down"}, "watch": {"w"}, "tasks": {"2"},
		"tasks-sessions": {"2", "tab"}, "tasks-detail": {"2", "right"}, "form": {"n", "enter"},
		"help": {"?"}, "palette": {"ctrl+p", "r"}, "confirm": {"x"}, "banner": {"b"}, "banner2": {"b", "b"},
		"calendar": {"3"}, "filter": {"/", "f", "l"}, "scope": {"2", "s", "s"},
	}
	for name, keys := range flows {
		for _, sz := range sizes {
			a := New(false)
			a.p.T.Source = "none"
			a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			press(a, keys...)
			lines := strings.Split(a.render(), "\n")
			if len(lines) != sz[1] {
				t.Errorf("%s %dx%d: %d lines, want %d", name, sz[0], sz[1], len(lines), sz[1])
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("%s %dx%d: line %d is %d wide", name, sz[0], sz[1], i, w)
					break
				}
			}
		}
	}
}

func TestEmptyAndTooSmall(t *testing.T) {
	a := New(true)
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(ansi.Strip(a.render()), "Press  n  to write your first task.") {
		t.Error("empty state missing")
	}
	a.Update(tea.WindowSizeMsg{Width: 52, Height: 14})
	if !strings.Contains(a.render(), "Terminal too small") {
		t.Error("too small message missing")
	}
}

func TestStopNeverConfirmsOnEnterDefault(t *testing.T) {
	a := New(false)
	press(a, "x", "enter")
	if a.toast != "" {
		t.Errorf("enter on default No must not stop: %q", a.toast)
	}
}
