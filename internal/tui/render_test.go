package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/tui/theme"
)

var sizes = [][2]int{{60, 16}, {80, 24}, {100, 30}, {140, 40}}

// Every screen must fill exactly w×h at every size, with no line wider than w.
func TestScreensFitAllSizes(t *testing.T) {
	flows := map[string][]string{
		"home": {}, "projects": {"2"}, "project-down": {"2", "j"}, "project-new": {"2", "n"}, "project-edit": {"2", "e"}, "project-delete": {"2", "x"}, "project-page": {"2", "enter"}, "project-page-down": {"2", "j", "j", "enter", "j"}, "project-page-detail": {"2", "j", "enter", "right"}, "project-page-new": {"2", "j", "enter", "n"}, "project-page-empty": {"2", "enter", "n", "esc", "esc"}, "home-down": {"down", "down", "down"}, "watch": {"v", "w"}, "tasks": {"3"},
		"tasks-sessions": {"3", "tab"}, "tasks-detail": {"3", "right"}, "form": {"n"}, "form-typed": {"n", "F", "i", "x", "enter", "p"}, "form-choices": {"n", "tab", "tab", "tab", "tab", "right", "tab", "right", "right"},
		"form-when": {"n", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "right", "right", "right", "tab"}, "form-edit": {"3", "e"},
		"form-buttons": {"n", "shift+tab", "shift+tab"}, "form-discard": {"n", "x", "esc"},
		"help": {"?"}, "palette": {"ctrl+p", "r"}, "confirm": {"v", "x"}, "banner": {"b"}, "banner2": {"b", "b"},
		"calendar": {"4"}, "calendar-day": {"4", "j", "l"}, "calendar-list": {"4", "v"}, "calendar-list-down": {"4", "v", "j", "j"},
		"calendar-month": {"4", ".", ",", "t"}, "calendar-enter": {"4", "enter", "j"}, "calendar-day-tasks": {"4", "o"}, "calendar-day-tasks-empty": {"4", "j", "o"}, "filter": {"/", "f", "l"}, "scope": {"3", "s", "s"},
		"home-list": {"v"}, "board-move": {"l", "l", "j", "l", "j"}, "board-todo": {"l", "l", "t"}, "board-filter": {"/", "z"},
		"tweak": {"l", "c"}, "tweak-typed": {"l", "c", "a", "b", "tab"}, "tweak-error": {"l", "c", "tab", "enter"}, "tweak-repos": {"l", "l", "j", "j", "c", "shift+tab", "l"}, "tweak-send": {"l", "c", "tab"}, "prompts": {"l", "P"}, "prompts-down": {"l", "P", "down", "down"},
		"detail-prompts": {"3", "enter", "P"}, "detail-tweak": {"3", "enter", "c"},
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
	press(a, "v", "x", "enter")
	if a.toast != "" {
		t.Errorf("enter on default No must not stop: %q", a.toast)
	}
}

// Calendar and form must fit at every size with no color (NO_COLOR) and with ASCII icons, and with no heat colors.
func TestCalendarAndFormInPlainModes(t *testing.T) {
	modes := map[string]func(*App){
		"nocolor":  func(a *App) { a.p.T = theme.None() },
		"ascii":    func(a *App) { a.p.ASCII = true },
		"terminal": func(a *App) { a.p.T = theme.Terminal() },
	}
	for name, setup := range modes {
		for _, keys := range [][]string{{"2"}, {"2", "e"}, {"2", "j", "enter"}, {"4"}, {"4", "v", "j"}, {"4", "j", "j", "l"}, {}, {"l", "c"}, {"l", "P"}, {"n"}, {"n", "tab", "tab", "tab", "tab", "right"}} {
			for _, sz := range sizes {
				a := New(false)
				setup(a)
				a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				press(a, keys...)
				lines := strings.Split(a.render(), "\n")
				if len(lines) != sz[1] {
					t.Errorf("%s %v %dx%d: %d lines", name, keys, sz[0], sz[1], len(lines))
				}
				for i, l := range lines {
					if ansi.StringWidth(l) > sz[0] {
						t.Errorf("%s %v %dx%d: line %d is %d wide", name, keys, sz[0], sz[1], i, ansi.StringWidth(l))
						break
					}
				}
			}
		}
	}
}
