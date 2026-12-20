package discord

import (
	"strings"
	"unicode/utf8"
)

// Chunks splits Markdown into messages of at most limit characters. It cuts at headings first, then at
// blank lines, then at lines, and packs whole parts together. A code block that is cut is closed at the end
// of one message and opened again at the start of the next. Tables become code blocks: Discord draws no tables.
func Chunks(text string, limit int) []string {
	text = strings.TrimSpace(tablesAsCode(text))
	var out []string
	for _, c := range split(text, limit-fenceRoom, 0) {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return closeFences(out)
}

const fenceRoom = 40 // characters kept free in each message to close and reopen a code block

// cuts say where a part may start, from the best place to the worst.
var cuts = []func(prev, line string) bool{
	func(_, line string) bool { return strings.HasPrefix(line, "#") },
	func(prev, _ string) bool { return strings.TrimSpace(prev) == "" },
	func(_, _ string) bool { return true },
}

func split(text string, limit, level int) []string {
	if utf8.RuneCountInString(text) <= limit {
		return []string{text}
	}
	if level == len(cuts) {
		return byRunes(text, limit)
	}
	units := parts(text, cuts[level])
	if len(units) == 1 {
		return split(text, limit, level+1)
	}
	var out []string
	cur := ""
	for _, u := range units {
		for _, p := range split(u, limit, level+1) {
			switch {
			case cur == "":
				cur = p
			case utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(p) <= limit:
				cur += "\n" + p
			default:
				out, cur = append(out, cur), p
			}
		}
	}
	return append(out, cur)
}

// parts cuts text before each line where cut says yes, but never inside a code block.
func parts(text string, cut func(prev, line string) bool) []string {
	lines := strings.Split(text, "\n")
	var out []string
	start, fence := 0, false
	for i, l := range lines {
		if i > start && !fence && cut(lines[i-1], l) {
			out, start = append(out, strings.Join(lines[start:i], "\n")), i
		}
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
	}
	return append(out, strings.Join(lines[start:], "\n"))
}

func byRunes(text string, limit int) []string {
	r := []rune(text)
	var out []string
	for len(r) > limit {
		out, r = append(out, string(r[:limit])), r[limit:]
	}
	return append(out, string(r))
}

// closeFences closes a code block left open at the end of a message and opens it again in the next one.
func closeFences(msgs []string) []string {
	open := "" // the opening line of the block that is still open, like ```go
	for i, m := range msgs {
		if open != "" {
			m = open + "\n" + m
		}
		open = ""
		for _, l := range strings.Split(m, "\n") {
			if t := strings.TrimSpace(l); strings.HasPrefix(t, "```") {
				if open == "" {
					open = t
				} else {
					open = ""
				}
			}
		}
		if open != "" {
			m += "\n```"
		}
		msgs[i] = m
	}
	return msgs
}

// tablesAsCode wraps each Markdown table (lines that start with |) in a code block, so its columns line up.
func tablesAsCode(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	fence, table := false, false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		isRow := !fence && strings.HasPrefix(t, "|")
		if isRow != table {
			out, table = append(out, "```"), isRow
		}
		if strings.HasPrefix(t, "```") {
			fence = !fence
		}
		out = append(out, l)
	}
	if table {
		out = append(out, "```")
	}
	return strings.Join(out, "\n")
}
