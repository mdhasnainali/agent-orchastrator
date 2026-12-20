package tui

import (
	"fmt"
	"os"
	"strings"

	"charm.land/glamour/v2"
)

// mdCache keeps rendered files, so a redraw does not render Markdown again.
var mdCache = map[string][]string{}

// markdownFile renders the Markdown file at path to lines of at most w cells.
func (a *App) markdownFile(path string, w int) []string {
	st, err := os.Stat(path)
	if err != nil {
		return []string{"Cannot read " + path + ": " + err.Error()}
	}
	style := "light"
	switch {
	case a.p.T.NoColor:
		style = "ascii"
	case a.p.T.Dark:
		style = "dark"
	}
	key := fmt.Sprint(path, st.ModTime().UnixNano(), w, style)
	if lines, ok := mdCache[key]; ok {
		return lines
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{"Cannot read " + path + ": " + err.Error()}
	}
	lines := renderMarkdown(string(data), w, style)
	mdCache[key] = lines
	return lines
}

// renderMarkdown draws Markdown with headings, bold, lists, code and tables. Plain text comes back on error.
func renderMarkdown(text string, w int, style string) []string {
	r, err := glamour.NewTermRenderer(glamour.WithStylePath(style), glamour.WithWordWrap(max(w-2, 10)))
	out := text
	if err == nil {
		if s, err := r.Render(text); err == nil {
			out = s
		}
	}
	lines := strings.Split(strings.Trim(out, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}
