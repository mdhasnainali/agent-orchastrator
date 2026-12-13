package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// press sends key names to the app, one by one.
func press(a *App, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "ctrl+p":
			msg = tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
		default:
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		a.Update(msg)
	}
}

// views are the key sequences that reach each screen from the start.
var views = map[string][]string{
	"home": {}, "watch": {"w"}, "tasks": {"2"}, "tasks-sessions": {"2", "tab"}, "tasks-detail": {"2", "right"},
	"form": {"n", "enter"}, "help": {"?"}, "palette": {"ctrl+p", "r"}, "confirm": {"x"},
	"banner-scheduler": {"b"}, "banner-error": {"b", "b"}, "calendar": {"3"}, "filter": {"/", "f", "l"},
}

// Dump writes every screen at four sizes to dir as .ansi (with color) and .txt (plain).
func Dump(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(views))
	for n := range views {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, sz := range [][2]int{{60, 16}, {80, 24}, {100, 30}, {140, 40}} {
		for _, n := range names {
			a := New(false)
			a.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			press(a, views[n]...)
			out := a.render()
			base := filepath.Join(dir, fmt.Sprintf("%s-%dx%d", n, sz[0], sz[1]))
			if err := os.WriteFile(base+".ansi", []byte(out+"\n"), 0o644); err != nil {
				return err
			}
			if err := os.WriteFile(base+".txt", []byte(ansi.Strip(out)+"\n"), 0o644); err != nil {
				return err
			}
		}
	}
	empty := New(true)
	empty.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return os.WriteFile(filepath.Join(dir, "empty-80x24.txt"), []byte(strings.TrimRight(ansi.Strip(empty.render()), "\n")+"\n"), 0o644)
}
