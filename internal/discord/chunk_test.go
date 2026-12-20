package discord

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunksKeepShortText(t *testing.T) {
	if got := Chunks("## Summary\nshort", 2000); len(got) != 1 || got[0] != "## Summary\nshort" {
		t.Fatalf("%q", got)
	}
}

// Long text is cut at headings, every message fits, nothing is lost, and a cut code block stays a code block.
func TestChunksSplitLongText(t *testing.T) {
	section := func(name string, n int) string {
		return "## " + name + "\n" + strings.Repeat("A line of the lesson about "+name+".\n", n)
	}
	code := "```go\n" + strings.Repeat("fmt.Println(\"hello\") # not a heading\n", 80) + "```"
	text := section("Lesson", 30) + "\n" + section("Key questions", 20) + "\n" + code + "\n" + section("Terms", 5)
	got := Chunks(text, 2000)
	if len(got) < 3 {
		t.Fatalf("want several messages, got %d", len(got))
	}
	all := ""
	for i, m := range got {
		if n := utf8.RuneCountInString(m); n > 2000 {
			t.Errorf("message %d has %d characters", i, n)
		}
		if strings.Count(m, "```")%2 != 0 {
			t.Errorf("message %d leaves a code block open:\n%s", i, m)
		}
		all += m + "\n"
	}
	if !strings.HasPrefix(got[0], "## Lesson") || strings.Count(all, "A line of the lesson") != 55 || strings.Count(all, "fmt.Println") != 80 {
		t.Errorf("text was lost or the first message does not start at the heading")
	}
	for _, m := range got {
		if strings.Contains(m, "## Key questions") && !strings.HasPrefix(m, "## Key questions") && !strings.Contains(m, "## Lesson") {
			t.Errorf("a section should start its message when it does not fit with the one before")
		}
	}
}

func TestTablesAsCode(t *testing.T) {
	got := tablesAsCode("Results:\n| Q | ok |\n|---|---|\n| 1 | no |\nend")
	if got != "Results:\n```\n| Q | ok |\n|---|---|\n| 1 | no |\n```\nend" {
		t.Fatalf("%q", got)
	}
}
