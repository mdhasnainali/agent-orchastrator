// Package theme turns the system theme into named color roles (tokens).
package theme

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Tokens are the only colors the UI may use. A nil color means "use the terminal default".
type Tokens struct {
	Text, TextStrong, TextMuted     color.Color
	Border, BorderFocus             color.Color
	Selection                       color.Color // nil: use reverse video (terminal) or bold only (no color)
	Surface                         color.Color
	Working, OK, Warn, Danger, Info color.Color
	Secondary                       color.Color
	Heat                            []color.Color // 4 backgrounds, busier day = stronger; nil when the theme has no known background
	Dark                            bool
	NoColor                         bool
	Source                          string // omarchy | terminal | none
}

// ParseColors reads `key = "value"` lines of colors.toml.
func ParseColors(data string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(data, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(k), "#") {
			continue
		}
		m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return m
}

func hex(s string) (color.RGBA, bool) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return color.RGBA{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}, true
}

func channel(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func luminance(c color.RGBA) float64 {
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

// Contrast is the WCAG contrast ratio of two colors.
func Contrast(a, b color.RGBA) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color.RGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

// Lift moves c toward fg in 5% steps until it has the contrast min against bg.
func Lift(c, bg, fg color.RGBA, min float64) color.RGBA {
	for t := 0.0; t < 1.0; t += 0.05 {
		if m := mix(c, fg, t); Contrast(m, bg) >= min {
			return m
		}
	}
	return fg
}

// heatRamp tints the background toward the accent in 4 steps. A step is weakened until the strong text
// (4.5:1) and the colored count chips (3:1) stay readable on it.
func heatRamp(bg, accent, fg color.RGBA, chips []color.RGBA) []color.Color {
	var out []color.Color
	for _, t := range []float64{0.14, 0.26, 0.38, 0.50} {
		c := mix(bg, accent, t)
		for ; t > 0.02; t -= 0.02 {
			c = mix(bg, accent, t)
			ok := Contrast(fg, c) >= 4.5
			for _, k := range chips {
				ok = ok && Contrast(k, c) >= 3.0
			}
			if ok {
				break
			}
		}
		out = append(out, c)
	}
	return out
}

// FromColors builds tokens from a parsed colors.toml.
func FromColors(m map[string]string) Tokens {
	get := func(key string, fallback color.RGBA) color.RGBA {
		if c, ok := hex(m[key]); ok {
			return c
		}
		return fallback
	}
	dark := m["mode"] != "light"
	bg := get("background", color.RGBA{0, 0, 0, 255})
	fg := get("foreground", color.RGBA{200, 200, 200, 255})
	lift := func(key string, min float64) color.Color { return Lift(get(key, fg), bg, fg, min) }
	accent := Lift(get("accent", fg), bg, fg, 4.5)
	chips := []color.RGBA{RGBA(lift("yellow", 4.5)), RGBA(lift("green", 4.5)), RGBA(lift("cyan", 4.5)), RGBA(lift("red", 4.5))}
	return Tokens{
		Heat: heatRamp(bg, accent, get("bright_foreground", fg), chips),
		Text: fg, TextStrong: get("bright_foreground", fg),
		TextMuted: lift("dark_foreground", 4.5),
		Border:    lift("muted", 2.5), BorderFocus: lift("accent", 4.5),
		Selection: get("selection", bg), Surface: get("lighter_background", bg),
		Working: lift("blue", 4.5), OK: lift("green", 4.5), Warn: lift("yellow", 4.5),
		Danger: lift("red", 4.5), Info: lift("cyan", 4.5), Secondary: lift("magenta", 4.5),
		Dark: dark, Source: "omarchy",
	}
}

// Background returns the theme background, for tests.
func Background(m map[string]string) color.RGBA { c, _ := hex(m["background"]); return c }

// RGBA converts a token to RGBA, for tests.
func RGBA(c color.Color) color.RGBA {
	r, g, b, _ := c.RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
}

// Terminal uses the terminal's own 16 colors. orch cannot lift them.
func Terminal() Tokens {
	return Tokens{
		TextStrong: lipgloss.White, TextMuted: lipgloss.BrightBlack, Border: lipgloss.BrightBlack,
		BorderFocus: lipgloss.Blue, Working: lipgloss.Blue, OK: lipgloss.Green, Warn: lipgloss.Yellow,
		Danger: lipgloss.Red, Info: lipgloss.Cyan, Secondary: lipgloss.Magenta, Dark: true, Source: "terminal",
	}
}

// None is the NO_COLOR theme.
func None() Tokens { return Tokens{NoColor: true, Dark: true, Source: "none"} }

// ColorsPath is the Omarchy theme file.
func ColorsPath() string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, _ := os.UserHomeDir()
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "omarchy", "current", "theme", "colors.toml")
}

// Load picks the first theme source that works: NO_COLOR, Omarchy, terminal colors.
func Load() Tokens {
	if _, set := os.LookupEnv("NO_COLOR"); set {
		return None()
	}
	if data, err := os.ReadFile(ColorsPath()); err == nil {
		return FromColors(ParseColors(string(data)))
	}
	return Terminal()
}

// Stamp changes when the Omarchy theme changes (the file is replaced on every switch).
func Stamp() string {
	st, err := os.Stat(ColorsPath())
	if err != nil {
		return ""
	}
	return st.ModTime().String() + strconv.FormatInt(st.Size(), 10)
}
