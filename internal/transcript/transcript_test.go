package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// One reply on two lines (same message id) counts once, with the counts of its last line.
const sample = `{"type":"user","timestamp":"2026-12-13T10:00:00Z","message":{"role":"user","content":"hi"}}
{"type":"assistant","timestamp":"2026-12-13T10:00:05Z","message":{"id":"m1","model":"claude-sonnet-5-5","content":[{"type":"text","text":"Looking."}],"usage":{"input_tokens":3,"output_tokens":5,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}}
{"type":"assistant","timestamp":"2026-12-13T10:00:06Z","message":{"id":"m1","model":"claude-sonnet-5-5","content":[{"type":"tool_use","name":"Read"}],"usage":{"input_tokens":3,"output_tokens":40,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}}
{"type":"assistant","timestamp":"2026-12-13T10:10:00Z","message":{"id":"m2","model":"claude-opus-5-5","content":[{"type":"text","text":"All done. 3 files changed."}],"usage":{"input_tokens":2,"output_tokens":60,"cache_read_input_tokens":1500,"cache_creation_input_tokens":100}}}
{"type":"assistant","isSidechain":true,"timestamp":"2026-12-13T10:11:00Z","message":{"id":"s1","model":"claude-haiku-5-5","content":[{"type":"text","text":"sub-agent text"}],"usage":{"input_tokens":1,"output_tokens":10,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}
not json
`

func TestParse(t *testing.T) {
	u, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if u.Turns != 3 || u.ToolCalls != 1 {
		t.Errorf("turns=%d tools=%d, want 3 and 1", u.Turns, u.ToolCalls)
	}
	if u.Input != 6 || u.Output != 110 || u.CacheRead != 2500 || u.CacheWrite != 300 || u.Total() != 2916 {
		t.Errorf("tokens = %d/%d/%d/%d total %d", u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Total())
	}
	if len(u.Models) != 3 || u.Models[0] != "claude-sonnet-5-5" || u.Models[1] != "claude-opus-5-5" {
		t.Errorf("models = %v", u.Models)
	}
	if u.Context != 1602 || u.Window() != 200_000 || u.Percent() != 0 {
		t.Errorf("context = %d of %d (%d%%): it is the last reply of the main chat, not the sub-agent", u.Context, u.Window(), u.Percent())
	}
	if u.Result != "All done. 3 files changed." {
		t.Errorf("result = %q: a sub-agent's text is not the result", u.Result)
	}
	if u.Duration().Minutes() != 11 {
		t.Errorf("duration = %v", u.Duration())
	}
}

func TestWindowGrowsPastTwoHundredK(t *testing.T) {
	if u := (Usage{Context: 150_000}); u.Percent() != 75 {
		t.Errorf("150k = %d%%", u.Percent())
	}
	if u := (Usage{Context: 250_000}); u.Window() != 1_000_000 || u.Percent() != 25 {
		t.Errorf("250k: window %d, %d%%", u.Window(), u.Percent())
	}
}

func TestReaderFindsFileAndKeepsAnswer(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "-home-me-app"), 0o755)
	path := filepath.Join(dir, "-home-me-app", "abc-123.jsonl")
	os.WriteFile(path, []byte(sample), 0o644)
	r := &Reader{Dir: dir, seen: map[string]cached{}}
	u, err := r.Get("abc-123")
	if err != nil || u.Turns != 3 {
		t.Fatalf("Get = %+v, %v", u, err)
	}
	os.WriteFile(path, []byte(sample+sample), 0o644) // the file grows: read again
	if u, _ = r.Get("abc-123"); u.Turns != 3 {       // same message ids, so the same replies
		t.Errorf("after growth turns = %d", u.Turns)
	}
	if _, err := r.Get("nope"); err == nil {
		t.Error("a missing file must be an error")
	}
	if _, err := r.Get("../x"); err == nil {
		t.Error("a bad id must be an error")
	}
}

func TestAddJoinsSessions(t *testing.T) {
	a, _ := Parse(strings.NewReader(sample))
	b := Usage{Turns: 2, Output: 4, Models: []string{"claude-opus-5-5", "claude-fable-5-2"}}
	a.Add(b)
	if a.Turns != 5 || a.Output != 114 || len(a.Models) != 4 {
		t.Errorf("sum = %+v", a)
	}
}
