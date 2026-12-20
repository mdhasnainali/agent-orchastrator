// Only your messages count; channel commands list, start and draft tasks; thread text continues the last session.
package chat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/discord"
	"orch/internal/runner"
	"orch/internal/task"
)

const fakeClaude = `#!/bin/sh
f="$FAKE_DIR/agents.json"
case "$1" in
  agents) cat "$f" ;;
  --bg) n=$3
    echo "{\"id\":\"id-$n\",\"cwd\":\"$PWD\",\"kind\":\"background\",\"startedAt\":9999999999999,\"sessionId\":\"sid-$n\",\"name\":\"$n\",\"state\":\"done\"}" >> "$FAKE_DIR/started"
    (echo '['; paste -sd, "$FAKE_DIR/started"; echo ']') > "$f" ;;
  --resume) echo "$2 $*" >> "$FAKE_DIR/resumed" ;;
  stop) echo "$2" >> "$FAKE_DIR/stopped" ;;
  *) exit 1 ;;
esac
`

// fakeDiscord hands out queued messages and records what the bot sends.
type fakeDiscord struct {
	mu    sync.Mutex
	inbox map[string][]discord.Message // channel -> messages waiting to be read
	sent  map[string][]string
	next  int
}

func (f *fakeDiscord) say(ch, author, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	m := discord.Message{ID: fmt.Sprintf("%05d", f.next), Content: text}
	m.Author.ID = author
	f.inbox[ch] = append(f.inbox[ch], m)
}

func (f *fakeDiscord) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[1]
	switch {
	case strings.HasSuffix(r.URL.Path, "/threads"):
		fmt.Fprint(w, `{"id":"th-new"}`)
	case r.Method == "GET":
		msgs := f.inbox[ch]
		f.inbox[ch] = nil
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
		json.NewEncoder(w).Encode(append([]discord.Message{}, msgs...))
	default:
		var body struct{ Content string }
		json.NewDecoder(r.Body).Decode(&body)
		f.sent[ch] = append(f.sent[ch], body.Content)
		fmt.Fprint(w, `{"id":"99999"}`)
	}
}

func (f *fakeDiscord) last(ch string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent[ch]) == 0 {
		return ""
	}
	return f.sent[ch][len(f.sent[ch])-1]
}

func setup(t *testing.T) (*Chat, *fakeDiscord, runner.Runner, string) {
	dir, proj := t.TempDir(), t.TempDir()
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte(fakeClaude), 0o755)
	os.WriteFile(filepath.Join(dir, "agents.json"), []byte("[]"), 0o644)
	t.Setenv("FAKE_DIR", dir)
	cfg := config.Config{TasksDir: filepath.Join(dir, "tasks"), ClaudePath: bin,
		Discord:  config.Discord{UserID: "me", DefaultChannel: "main"},
		Projects: map[string]config.Project{"shop": {Path: proj, DiscordChannel: "shopch", Permission: "bypassPermissions"}}}
	fake := &fakeDiscord{inbox: map[string][]discord.Message{}, sent: map[string][]string{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	bot := &discord.Bot{Token: "x", API: server.URL, State: filepath.Join(dir, "discord.json"), HTTP: server.Client()}
	c := &Chat{Bot: bot, Load: func() (config.Config, error) { return cfg, nil }, Log: func(string, ...any) {}}
	c.Tick() // the first read only marks where reading starts
	r := runner.New(cfg)
	r.Claude = claudecli.Client{Path: bin}
	return c, fake, r, dir
}

func TestChannelCommands(t *testing.T) {
	c, fake, r, _ := setup(t)
	for _, tk := range []task.Task{{Title: "Shop fix", Project: "shop", Prompt: "p", Status: "review"},
		{Title: "Old", Project: "shop", Prompt: "p", Status: "done"}, {Title: "Notes", Dir: "/tmp", Prompt: "p"}} {
		if err := r.Store.Save(&tk); err != nil {
			t.Fatal(err)
		}
	}
	fake.say("main", "someone-else", "!tasks")
	c.Tick()
	if got := fake.last("main"); got != "" {
		t.Fatalf("answered another user: %q", got)
	}
	fake.say("main", "me", "!tasks")
	c.Tick()
	if got := fake.last("main"); got != "T1 · review · Shop fix\nT3 · todo · Notes" {
		t.Errorf("!tasks in main:\n%s", got)
	}
	fake.say("shopch", "me", "!tasks all")
	c.Tick()
	if got := fake.last("shopch"); strings.Contains(got, "Notes") || !strings.Contains(got, "Old") {
		t.Errorf("!tasks all in the shop channel:\n%s", got)
	}
	fake.say("main", "me", "!run t3")
	c.Tick()
	if got := fake.last("main"); got != "Started T3 run 1. News comes in its thread." {
		t.Errorf("!run: %q", got)
	}
}

func TestNewDraft(t *testing.T) {
	c, fake, r, _ := setup(t)
	c.Ask = func(_ runner.Runner, _, input string) (string, error) {
		if !strings.Contains(input, "Use project shop.") || !strings.Contains(input, "repo main: ") {
			t.Errorf("input: %q", input)
		}
		return "Here it is:\n```json\n" + `{"title":"Fix login","project":"shop","prompt":"Fix the login test.","schedule":"0 9 * * 1-5"}` + "\n```", nil
	}
	fake.say("shopch", "me", "!new fix login every weekday at 9")
	c.Tick()
	if got := fake.last("shopch"); !strings.HasPrefix(got, "## Draft task") || !strings.Contains(got, "Schedule: 0 9 * * 1-5") {
		t.Fatalf("draft:\n%s", got)
	}
	fake.say("shopch", "me", "!yes")
	c.Tick()
	saved, err := r.Store.Get("T1")
	if err != nil || saved.Title != "Fix login" || saved.Permission != "" || !saved.Isolate {
		t.Fatalf("saved %+v, %v (bypassPermissions must never come from a draft)", saved, err)
	}
	fake.say("shopch", "me", "!yes")
	c.Tick()
	if got := fake.last("shopch"); !strings.HasPrefix(got, "There is no draft") {
		t.Errorf("second !yes: %q", got)
	}
}

// In a multi-repo project the draft takes Claude's repos and lead, but only real ones; the channel's project wins.
func TestDraftPicksRepos(t *testing.T) {
	cfg := config.Config{Models: []string{"sonnet", "opus"}, Projects: map[string]config.Project{
		"shop": {Model: "sonnet", Repos: map[string]config.Repo{"be": {Path: "/be"}, "fe": {Path: "/fe"}, "ops": {Path: "/ops"}}}}}
	in := draftInput(cfg, "shop", "add a field")
	for _, want := range []string{"Use project shop.", "repo be: /be", "repo ops: /ops", "Models: sonnet, opus"} {
		if !strings.Contains(in, want) {
			t.Errorf("the input has no %q:\n%s", want, in)
		}
	}
	out := `{"title":"Add field","project":"other","repos":["fe","be","nope"],"lead":"be","prompt":"p","model":"gpt","effort":"high"}`
	tk, notes, err := parseDraft(cfg, "shop", out)
	if err != nil || tk.Project != "shop" || strings.Join(tk.RepoOrder(), ",") != "be,fe" || tk.Model != "sonnet" || tk.Effort != "high" || len(notes) != 0 {
		t.Fatalf("draft %+v, notes %v, err %v", tk, notes, err)
	}
	tk, notes, _ = parseDraft(cfg, "shop", `{"title":"x","repos":[],"prompt":"p"}`)
	if len(tk.Repos) != 3 || len(notes) != 1 {
		t.Errorf("no repo picked: want every repo and a note, got %v %v", tk.Repos, notes)
	}
	if text := showDraft(tk, notes); !strings.Contains(text, "- Repos: be, fe, ops") || !strings.Contains(text, "Note: Claude picked no repo") {
		t.Errorf("the draft must show the repos and the note:\n%s", text)
	}
}

func TestThreadReply(t *testing.T) {
	c, fake, r, dir := setup(t)
	tk := task.Task{Title: "Quiz", Dir: dir, Prompt: "p", Isolate: false}
	r.Store.Save(&tk)
	if _, err := r.Run(tk, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := c.Bot.Deliver(discord.Route(config.Config{Discord: config.Discord{DefaultChannel: "main"}}, tk, nil), "[T1 run 1] started"); err != nil { // makes the thread th-new
		t.Fatal(err)
	}
	fake.say("th-new", "me", "B, because the loop ends first")
	c.Tick()
	resumed, _ := os.ReadFile(filepath.Join(dir, "resumed"))
	if !strings.HasPrefix(string(resumed), "sid-") || !strings.Contains(string(resumed), "B, because the loop ends first") {
		t.Fatalf("resumed: %q", resumed)
	}
	if got := fake.last("th-new"); !strings.HasPrefix(got, "Sent to the session") {
		t.Errorf("answer: %q", got)
	}
	fake.say("th-new", "me", "!status")
	c.Tick()
	if got := fake.last("th-new"); !strings.Contains(got, "run 2 ·") || strings.Contains(got, "run 1 ·") {
		t.Errorf("a continued session must show once, under its newest run:\n%s", got)
	}
	fake.say("th-new", "me", "!stop")
	c.Tick()
	if got := fake.last("th-new"); got != "Stopped T1 run 2." {
		t.Errorf("!stop: %q", got)
	}
}

// In a goal's channel, a session's thread answers that session, and the channel itself the last one used.
func TestGoalSessionThread(t *testing.T) {
	c, fake, r, dir := setup(t)
	tk := task.Task{Title: "Book", Kind: "goal", Dir: dir, Prompt: "p", Isolate: false}
	r.Store.Save(&tk)
	r.Run(tk, "manual")
	runs, _ := r.Store.ReadRuns(tk.ID)
	first := runs[0]
	cfg := config.Config{Discord: config.Discord{GuildID: "g"}}
	if err := c.Bot.Deliver(discord.Route(cfg, tk, &first), "[T1 run 1] needs you"); err != nil { // channel 99999, thread th-new
		t.Fatal(err)
	}
	r.Run(tk, "manual") // a newer session
	fake.say("th-new", "me", "answer for run 1")
	c.Tick()
	resumed, _ := os.ReadFile(filepath.Join(dir, "resumed"))
	if !strings.HasPrefix(string(resumed), first.SessionID+" ") {
		t.Fatalf("the reply must go to the thread's own session %s: %q", first.SessionID, resumed)
	}
	fake.say("99999", "me", "hello")
	c.Tick()
	if got := fake.last("99999"); !strings.HasPrefix(got, "Sent to the session") {
		t.Fatalf("text in the goal channel must go to the last session: %q", got)
	}
}
