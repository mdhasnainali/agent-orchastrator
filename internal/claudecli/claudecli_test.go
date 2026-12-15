package claudecli

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	tests := []struct {
		name string
		spec Spec
		want []string
	}{
		{"new minimal", Spec{Name: "T1-a-r1", Prompt: "hi", Isolate: true},
			[]string{"--bg", "--name", "T1-a-r1", "--", "hi"}},
		{"new full", Spec{Name: "T1-a-r1", Prompt: "hi", Model: "sonnet", Effort: "high",
			Permission: "dontAsk", AllowedTools: []string{"Read", "Bash(git *)"}, AddDirs: []string{"/x"}, Isolate: true},
			[]string{"--bg", "--name", "T1-a-r1", "--model", "sonnet", "--effort", "high",
				"--permission-mode", "dontAsk", "--add-dir", "/x", "--allowedTools", "Read,Bash(git *)", "--", "hi"}},
		{"no isolate", Spec{Name: "n", Prompt: "p"},
			[]string{"--bg", "--name", "n", "--settings", `{"worktree":{"bgIsolation":"none"}}`, "--", "p"}},
		{"resume", Spec{Start: "resume", BaseSession: "abc", Prompt: "p", Isolate: true},
			[]string{"--resume", "abc", "--bg", "--", "p"}},
		{"fork", Spec{Start: "fork", BaseSession: "abc", Prompt: "p", Model: "opus", Isolate: true},
			[]string{"--resume", "abc", "--fork-session", "--bg", "--model", "opus", "--", "p"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildArgs(tt.spec)
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q, %v\nwant %q", got, err, tt.want)
			}
		})
	}
}

func TestBuildArgsErrors(t *testing.T) {
	if _, err := BuildArgs(Spec{Start: "fork", Prompt: "p"}); err == nil {
		t.Error("fork without base session must fail")
	}
	if _, err := BuildArgs(Spec{Prompt: strings.Repeat("x", MaxPromptBytes+1)}); err == nil {
		t.Error("huge prompt must fail")
	}
}

func TestParseAgents(t *testing.T) {
	in := `[{"id":"60edf752","cwd":"/a","kind":"background","startedAt":1,"sessionId":"60edf752-63f3","name":"n","state":"blocked"},
	{"pid":5,"cwd":"/b","kind":"interactive","sessionId":"x","name":"m","status":"idle"}]`
	got, err := ParseAgents([]byte(in))
	if err != nil || len(got) != 2 || got[0].State != "blocked" || got[1].Status != "idle" || got[0].ID != "60edf752" {
		t.Fatalf("bad parse: %+v %v", got, err)
	}
}

func TestOptimizeArgs(t *testing.T) {
	got := OptimizeArgs("sonnet")
	want := []string{"-p", "--model", "sonnet", "--effort", "low", "--tools", "", "--no-session-persistence", "--permission-prompts", "none"}
	if !reflect.DeepEqual(got[:len(want)], want) || got[len(got)-2] != "--system-prompt" {
		t.Fatalf("got %q", got)
	}
}
