package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// In the list view of a wide window, Home shows the projects with what runs in each one.
func TestHomeDashboard(t *testing.T) {
	a := New(false)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(a, "v")
	lines := strings.Split(ansi.Strip(a.render()), "\n")
	body := strings.Join(lines[1:], "\n")
	// The project that needs you is first; a project with nothing running shows a dash.
	first := strings.Index(body, "previa-api  ▲ 1 needs you")
	second := strings.Index(body, "vault       ● 1 working")
	if first < 0 || second < first {
		t.Errorf("projects panel is missing or in the wrong order:\n%s", body)
	}
}

func TestHomeDashboardWhenEmpty(t *testing.T) {
	a := New(true)
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	out := ansi.Strip(a.render())
	if !strings.Contains(out, "Press  n  to write your first task.") {
		t.Errorf("empty Home must show the empty message:\n%s", out)
	}
}
