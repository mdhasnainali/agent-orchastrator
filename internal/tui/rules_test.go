package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Screens must ask the theme for colors. No raw colors in this package.
func TestNoRawColors(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, _ := os.ReadFile(f)
		if strings.Contains(string(data), "lipgloss.Color(") {
			t.Errorf("%s uses lipgloss.Color(; use a theme token", f)
		}
	}
}

func TestAsciiAndNoColorStayReadable(t *testing.T) {
	a := New(false)
	a.p.ASCII = true
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out := a.render()
	if !strings.Contains(out, "!") || strings.Contains(out, "▲ T12") {
		t.Error("ascii icons not used")
	}
	t.Setenv("NO_COLOR", "1")
	b := New(false)
	b.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if out := b.render(); out != ansi.Strip(out) && strings.Contains(out, "\x1b[3") {
		t.Error("NO_COLOR output contains color codes")
	}
}
