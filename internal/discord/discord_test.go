// The bot makes one thread per task, reuses it, makes a new one when it is gone, waits on 429, and never pings.
package discord

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orch/internal/config"
	"orch/internal/task"
)

type fakeDiscord struct {
	mu       sync.Mutex
	threads  int
	channels int
	sent     map[string][]map[string]any // channel id -> message bodies
	gone     map[string]bool             // thread ids that answer 404
	limitOne bool                        // answer the first message with 429
}

func (f *fakeDiscord) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bot secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // channels/<id>/<what>
	if len(parts) == 2 {                                       // GET channels/<id>: is it still there?
		if f.gone[parts[1]] {
			w.WriteHeader(http.StatusNotFound)
		}
		fmt.Fprint(w, `{}`)
		return
	}
	switch parts[2] {
	case "channels": // guilds/<id>/channels
		f.channels++
		fmt.Fprintf(w, `{"id":"ch%d"}`, f.channels)
	case "threads":
		if f.gone[parts[1]] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.threads++
		fmt.Fprintf(w, `{"id":"th%d"}`, f.threads)
	case "messages":
		if f.limitOne {
			f.limitOne = false
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"retry_after":0.01}`)
			return
		}
		if f.gone[parts[1]] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.sent[parts[1]] = append(f.sent[parts[1]], body)
		fmt.Fprint(w, `{"id":"m1"}`)
	}
}

func TestDeliver(t *testing.T) {
	fake := &fakeDiscord{sent: map[string][]map[string]any{}, gone: map[string]bool{}}
	server := httptest.NewServer(fake)
	defer server.Close()
	bot := &Bot{Token: "secret", API: server.URL, State: filepath.Join(t.TempDir(), "discord.json"), HTTP: server.Client()}
	t12 := task.Task{ID: "T12", Title: "Clean Code"}
	in := func(ch string) To { return Route(config.Config{Discord: config.Discord{DefaultChannel: ch}}, t12, nil) }

	fake.limitOne = true
	for _, text := range []string{"[T12 run 1] started", "[T12 run 1] is ready"} {
		if err := bot.Deliver(in("chan"), text); err != nil {
			t.Fatal(err)
		}
	}
	if fake.threads != 1 || len(fake.sent["th1"]) != 2 {
		t.Fatalf("threads=%d sent=%v", fake.threads, fake.sent)
	}
	if mentions := fake.sent["th1"][0]["allowed_mentions"].(map[string]any)["parse"].([]any); len(mentions) != 0 {
		t.Errorf("mentions are on: %v", mentions)
	}

	fake.gone["th1"] = true // deleted by hand
	if err := bot.Deliver(in("chan"), "again"); err != nil || fake.threads != 2 || len(fake.sent["th2"]) != 1 {
		t.Fatalf("after delete: err=%v threads=%d sent=%v", err, fake.threads, fake.sent)
	}
	if err := bot.Deliver(in("other"), "moved"); err != nil || fake.threads != 3 {
		t.Fatalf("a new channel should get a new thread: err=%v threads=%d", err, fake.threads)
	}

	long := strings.Repeat("é", 3000)
	if _, err := bot.Send("chan2", long); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, m := range fake.sent["chan2"] {
		n := len([]rune(m["content"].(string)))
		if n > maxContent {
			t.Errorf("a message has %d characters", n)
		}
		total += n
	}
	if len(fake.sent["chan2"]) != 2 || total != 3000 {
		t.Errorf("long text must go whole, in 2 messages: %d messages, %d characters", len(fake.sent["chan2"]), total)
	}
}

func TestRoute(t *testing.T) {
	cfg := config.Config{Discord: config.Discord{DefaultChannel: "main", GuildID: "g"},
		Projects: map[string]config.Project{"shop": {}, "blog": {DiscordChannel: "blog-ch"}}}
	run := &task.Run{Run: 3, SessionID: "s3", At: "2026-12-19T08:00:00Z"}
	cases := []struct {
		t    task.Task
		want To
	}{
		{task.Task{ID: "T1", Title: "Loose"}, To{Channel: "main", Thread: "T1", ThreadName: "T1 · Loose", Task: "T1"}},
		{task.Task{ID: "T2", Title: "Fix", Project: "blog"}, To{Channel: "blog-ch", Thread: "T2", ThreadName: "T2 · Fix", Task: "T2"}},
		{task.Task{ID: "T3", Title: "Add", Project: "shop"}, To{Guild: "g", Own: "project:shop", Name: "shop", Thread: "T3", ThreadName: "T3 · Add", Task: "T3"}},
		{task.Task{ID: "T4", Title: "Clean Code", Kind: "goal"}, To{Guild: "g", Own: "goal:T4", Name: "clean-code", Thread: "T4/s3",
			ThreadName: "Run 3 · " + time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC).Local().Format("Mon 2 Jan"), Task: "T4", Session: "s3"}},
	}
	for _, c := range cases {
		if got := Route(cfg, c.t, run); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.t.ID, got, c.want)
		}
	}
	plan := task.Task{ID: "T5", Title: "Plan · Clean Code", Kind: "plan", Goal: "T4"}
	if got := Route(cfg, plan, run); got.Own != "goal:T4" || got.Name != "clean-code" || got.Task != "T5" || got.Thread != "T5/s3" {
		t.Errorf("a plan goes to its goal's channel, in its own thread: %+v", got)
	}
	if got := Route(cfg, cases[3].t, nil); got.Thread != "" || got.Own != "goal:T4" {
		t.Errorf("goal news with no session goes in the goal channel itself: %+v", got)
	}
	cfg.Discord.GuildID = ""
	if got := Route(cfg, cases[2].t, run); got.Channel != "main" {
		t.Errorf("with no guild_id a project with no channel uses the default: %+v", got)
	}
}

// A goal channel is made once, each session gets its own thread, and a deleted channel is made again.
func TestGoalChannel(t *testing.T) {
	fake := &fakeDiscord{sent: map[string][]map[string]any{}, gone: map[string]bool{}}
	server := httptest.NewServer(fake)
	defer server.Close()
	bot := &Bot{Token: "secret", API: server.URL, State: filepath.Join(t.TempDir(), "discord.json"), HTTP: server.Client(), Log: t.Logf}
	cfg := config.Config{Discord: config.Discord{GuildID: "g"}}
	goal := task.Task{ID: "T4", Title: "Clean Code", Kind: "goal"}
	for _, r := range []*task.Run{{Run: 1, SessionID: "a"}, {Run: 1, SessionID: "a"}, {Run: 2, SessionID: "b"}, nil} {
		if err := bot.Deliver(Route(cfg, goal, r), "x"); err != nil {
			t.Fatal(err)
		}
	}
	if fake.channels != 1 || fake.threads != 2 || len(fake.sent["th1"]) != 2 || len(fake.sent["th2"]) != 1 || len(fake.sent["ch1"]) != 1 {
		t.Fatalf("channels=%d threads=%d sent=%v", fake.channels, fake.threads, fake.sent)
	}
	if th := bot.Threads(); len(th) != 2 || bot.Made()["goal:T4"] != "ch1" {
		t.Fatalf("threads=%+v made=%v", th, bot.Made())
	}
	fake.gone["ch1"] = true // the channel was deleted by hand
	if err := bot.Deliver(Route(cfg, goal, &task.Run{Run: 3, SessionID: "c"}), "y"); err != nil || fake.channels != 2 || len(fake.sent["th3"]) != 1 {
		t.Fatalf("a deleted channel must be made again: err=%v channels=%d sent=%v", err, fake.channels, fake.sent)
	}
}
