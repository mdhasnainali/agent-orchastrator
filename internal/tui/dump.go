package tui

import (
	"html"
	"regexp"
	"strconv"

	"fmt"
	"orch/internal/tui/theme"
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
		case "shift+tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		case "ctrl+c":
			msg = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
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
	"form": {"n"}, "form-filled": {"n", "F", "i", "x", " ", "f", "l", "a", "k", "y", "tab", "T", "h", "e", " ", "t", "e", "s", "t", " ", "f", "a", "i", "l", "s", "tab"},
	"form-schedule": {"n", "t", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "tab", "right", "right", "right", "tab", "right", "tab", "tab"}, "form-edit": {"2", "e"}, "help": {"?"}, "palette": {"ctrl+p", "r"}, "confirm": {"x"},
	"banner-scheduler": {"b"}, "banner-error": {"b", "b"}, "calendar": {"3"}, "calendar-list": {"3", "v"}, "filter": {"/", "f", "l"},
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
			if err := os.WriteFile(base+".html", []byte(toHTML(out, sz[0], sz[1])), 0o644); err != nil {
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

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// toHTML turns styled terminal output into a page that looks like the terminal.
func toHTML(s string, cols, rows int) string {
	bg, fg := "#1a1b26", "#a9b1d6"
	if data, err := os.ReadFile(theme.ColorsPath()); err == nil {
		m := theme.ParseColors(string(data))
		if m["background"] != "" {
			bg, fg = m["background"], m["foreground"]
		}
	}
	var out strings.Builder
	var color, back string
	var bold, reverse bool
	open := false
	style := func() string {
		c, b := color, back
		if reverse {
			c, b = b, c
			if c == "" {
				c = bg
			}
			if b == "" {
				b = fg
			}
		}
		st := ""
		if c != "" {
			st += "color:" + c + ";"
		}
		if b != "" {
			st += "background:" + b + ";"
		}
		if bold {
			st += "font-weight:bold;"
		}
		return st
	}
	pos := 0
	emit := func(text string) {
		if text == "" {
			return
		}
		if open {
			out.WriteString("</span>")
		}
		out.WriteString(`<span style="` + style() + `">` + html.EscapeString(text) + "</span>")
		open = false
	}
	for _, loc := range sgr.FindAllStringSubmatchIndex(s, -1) {
		emit(s[pos:loc[0]])
		pos = loc[1]
		p := strings.Split(s[loc[2]:loc[3]], ";")
		for i := 0; i < len(p); i++ {
			n, _ := strconv.Atoi(p[i])
			switch {
			case n == 0:
				color, back, bold, reverse = "", "", false, false
			case n == 1:
				bold = true
			case n == 7:
				reverse = true
			case n == 22:
				bold = false
			case n == 27:
				reverse = false
			case n == 39:
				color = ""
			case n == 49:
				back = ""
			case (n == 38 || n == 48) && i+4 < len(p) && p[i+1] == "2":
				r, _ := strconv.Atoi(p[i+2])
				g, _ := strconv.Atoi(p[i+3])
				b, _ := strconv.Atoi(p[i+4])
				c := fmt.Sprintf("#%02x%02x%02x", r, g, b)
				if n == 38 {
					color = c
				} else {
					back = c
				}
				i += 4
			case n >= 30 && n <= 37, n >= 90 && n <= 97:
				color = ansi16[n%10+map[bool]int{true: 8, false: 0}[n >= 90]]
			}
		}
	}
	emit(s[pos:])
	return fmt.Sprintf(`<!doctype html><meta charset="utf-8"><body style="margin:0;background:%s"><pre style="margin:0;padding:12px;color:%s;font:15px/1.25 'JetBrainsMono Nerd Font','DejaVu Sans Mono',monospace;width:%dch;height:%dem">%s</pre>`,
		bg, fg, cols, rows*5/4+1, out.String())
}

var ansi16 = []string{"#1e1e2e", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#cba6f7", "#94e2d5", "#cdd6f4",
	"#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#cba6f7", "#94e2d5", "#ffffff"}
