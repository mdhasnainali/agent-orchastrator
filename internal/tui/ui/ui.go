// Package ui has the small drawing pieces: painter, badges, panels, footer, spinner.
package ui

import (
	"image/color"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"orch/internal/tui/theme"
)

type State int

const (
	Needs State = iota
	Working
	Ready
	Failed
	Stopped
	Scheduled
	Todo
	Done
	Review
)

type badge struct{ unicode, ascii, word string }

var badges = map[State]badge{
	Needs: {"▲", "!", "Needs you"}, Working: {"●", "*", "Working"}, Ready: {"✓", "+", "Ready"},
	Failed: {"✗", "x", "Failed"}, Stopped: {"■", "-", "Stopped"}, Scheduled: {"◆", "@", "Scheduled"},
	Todo: {"○", "o", "To do"}, Done: {"✓", "+", "Done"}, Review: {"◎", "?", "Review"},
}

// Painter applies tokens. It is the only place that turns a token into a style.
type Painter struct {
	T     theme.Tokens
	ASCII bool
}

func (p Painter) token(s State) color.Color {
	switch s {
	case Needs:
		return p.T.Warn
	case Working:
		return p.T.Working
	case Ready:
		return p.T.OK
	case Failed:
		return p.T.Danger
	case Scheduled:
		return p.T.Info
	case Review:
		return p.T.Secondary
	}
	return p.T.TextMuted
}

// Badge gives the symbol, the word and the color of a state. Never color alone.
func (p Painter) Badge(s State) (sym, word string, c color.Color) {
	b := badges[s]
	sym = b.unicode
	if p.ASCII {
		sym = b.ascii
	}
	return sym, b.word, p.token(s)
}

// Fg is a style with a token color. A nil color leaves the terminal default.
func (p Painter) Fg(c color.Color) lipgloss.Style {
	st := lipgloss.NewStyle()
	if c != nil && !p.T.NoColor {
		st = st.Foreground(c)
	}
	return st
}

// Seg renders one piece of a row. sel adds the selection background (or reverse video).
func (p Painter) Seg(text string, fg color.Color, bold, sel bool) string {
	st := p.Fg(fg).Bold(bold)
	if sel {
		switch {
		case p.T.NoColor:
			st = st.Bold(true)
		case p.T.Selection != nil:
			st = st.Background(p.T.Selection)
		default:
			st = st.Reverse(true)
		}
	}
	return st.Render(text)
}

// On renders text with a background. A nil bg (no heat in this theme) leaves the background alone.
func (p Painter) On(text string, fg, bg color.Color, bold bool) string {
	st := p.Fg(fg).Bold(bold)
	if bg != nil && !p.T.NoColor {
		st = st.Background(bg)
	}
	return st.Render(text)
}

// Heat is the background for a day with n items: 1 is faint, 4 or more is strongest. nil for 0.
func (p Painter) Heat(n int) color.Color {
	if n <= 0 || len(p.T.Heat) == 0 {
		return nil
	}
	return p.T.Heat[min(n, len(p.T.Heat))-1]
}

func (p Painter) Muted(s string) string  { return p.Fg(p.T.TextMuted).Render(s) }
func (p Painter) Strong(s string) string { return p.Fg(p.T.TextStrong).Bold(true).Render(s) }
func (p Painter) Plain(s string) string  { return p.Fg(p.T.Text).Render(s) }

// Row builds one list row: marker, badge symbol, and text segments, padded to width.
// parts are pre-rendered by the caller with sel already applied.
func (p Painter) Row(selected, focused bool, state State, w int, text func(sel bool) string) string {
	marker := " "
	if selected {
		marker = p.Fg(p.T.BorderFocus).Bold(true).Render("▌")
	}
	show := selected && focused
	sym, _, c := p.Badge(state)
	line := marker + p.Seg(sym, c, false, show) + p.Seg(" ", nil, false, show) + text(show)
	return PadTo(line, w, func(s string) string { return p.Seg(s, nil, false, show) })
}

// PadTo cuts a styled line to w cells and pads it with fill(spaces).
func PadTo(s string, w int, fill func(string) string) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if gap := w - ansi.StringWidth(s); gap > 0 {
		s += fill(strings.Repeat(" ", gap))
	}
	return s
}

func plain(s string) string { return s }

// Fit cuts or pads a line to exactly w cells.
func Fit(s string, w int) string { return PadTo(s, w, plain) }

// Panel draws a rounded box of exactly w×h with a title in the top border.
func (p Painter) Panel(title string, lines []string, w, h int, focused bool) string {
	bc := p.T.Border
	if focused {
		bc = p.T.BorderFocus
	}
	b := p.Fg(bc)
	tl := p.Fg(p.T.TextMuted)
	if focused {
		tl = p.Fg(p.T.BorderFocus).Bold(true)
	}
	inner := w - 2
	t := ""
	if title != "" {
		t = " " + title + " "
	}
	if ansi.StringWidth(t) > inner-3 {
		t = ansi.Truncate(t, max(inner-3, 0), "…")
	}
	top := b.Render("╭─") + tl.Render(t) + b.Render(strings.Repeat("─", max(inner-1-ansi.StringWidth(t), 0))+"╮")
	out := []string{top}
	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out = append(out, b.Render("│")+" "+Fit(line, inner-2)+" "+b.Render("│"))
	}
	out = append(out, b.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(out, "\n")
}

// Beside joins two multi-line blocks side by side, with a one-cell gutter between them.
func Beside(l, r string) string { return lipgloss.JoinHorizontal(lipgloss.Top, l, " ", r) }

// Spinner frames all have the same width.
var spinnerFrames = []string{"●∙∙", "∙●∙", "∙∙●", "∙●∙"}

func Spinner(frame int, still bool) string {
	if still {
		return "●"
	}
	return spinnerFrames[frame%len(spinnerFrames)]
}

// Still is true when motion must stay off: SSH, or reduce_motion.
func Still() bool {
	return os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("ORCH_REDUCE_MOTION") != ""
}

// Popup draws a bordered box in the middle of a w×h screen (it replaces the screen content).
func (p Painter) Popup(title string, lines []string, w, h, boxW int) string {
	boxW = min(boxW, w)
	boxH := min(len(lines)+4, h)
	box := p.Panel(title, append([]string{""}, append(lines, "")...), boxW, boxH, true)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}
