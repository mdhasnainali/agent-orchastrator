package theme

import (
	"os"
	"path/filepath"
	"testing"
)

// Every Omarchy theme must meet the minimum contrast after lifting.
func TestContrastAllThemes(t *testing.T) {
	files, _ := filepath.Glob("../../../testdata/themes/*.toml")
	if len(files) != 24 {
		t.Fatalf("found %d theme files, want 24", len(files))
	}
	for _, f := range files {
		data, _ := os.ReadFile(f)
		m := ParseColors(string(data))
		tok, bg := FromColors(m), Background(m)
		check := func(name string, c interface{ RGBA() (r, g, b, a uint32) }, min float64) {
			if got := Contrast(RGBA(c), bg); got < min-0.05 {
				t.Errorf("%s: %s contrast %.2f < %.1f", filepath.Base(f), name, got, min)
			}
		}
		check("text", tok.Text, 4.5)
		check("textMuted", tok.TextMuted, 4.5)
		check("border", tok.Border, 2.5)
		for name, c := range map[string]interface{ RGBA() (r, g, b, a uint32) }{
			"borderFocus": tok.BorderFocus, "working": tok.Working, "ok": tok.OK, "warn": tok.Warn,
			"danger": tok.Danger, "info": tok.Info, "secondary": tok.Secondary,
		} {
			check(name, c, 4.5)
		}
		for i, h := range tok.Heat {
			if got := Contrast(RGBA(tok.TextStrong), RGBA(h)); got < 4.5 {
				t.Errorf("%s: strong text on heat %d %.2f < 4.5", filepath.Base(f), i, got)
			}
			for name, c := range map[string]interface{ RGBA() (r, g, b, a uint32) }{"warn": tok.Warn, "ok": tok.OK, "info": tok.Info, "danger": tok.Danger} {
				if got := Contrast(RGBA(c), RGBA(h)); got < 3.0 {
					t.Errorf("%s: %s on heat %d %.2f < 3.0", filepath.Base(f), name, i, got)
				}
			}
		}
		if len(tok.Heat) != 4 {
			t.Errorf("%s: heat has %d steps, want 4", filepath.Base(f), len(tok.Heat))
		}
		if got := Contrast(RGBA(tok.Text), RGBA(tok.Selection)); got < 4.5 {
			t.Errorf("%s: text on selection %.2f < 4.5", filepath.Base(f), got)
		}
	}
}

func TestParseColors(t *testing.T) {
	m := ParseColors("mode = \"dark\"\n# c\nbackground = \"#1a1b26\"\n")
	if m["mode"] != "dark" || m["background"] != "#1a1b26" {
		t.Fatal(m)
	}
}
