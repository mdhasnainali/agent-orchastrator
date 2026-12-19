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

	"orch/internal/task"
)

type fakeDiscord struct {
	mu       sync.Mutex
	threads  int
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
	switch parts[2] {
	case "threads":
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

	fake.limitOne = true
	for _, text := range []string{"[T12 run 1] started", "[T12 run 1] is ready"} {
		if err := bot.Deliver("chan", t12, text); err != nil {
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
	if err := bot.Deliver("chan", t12, "again"); err != nil || fake.threads != 2 || len(fake.sent["th2"]) != 1 {
		t.Fatalf("after delete: err=%v threads=%d sent=%v", err, fake.threads, fake.sent)
	}
	if err := bot.Deliver("other", t12, "moved"); err != nil || fake.threads != 3 {
		t.Fatalf("a new channel should get a new thread: err=%v threads=%d", err, fake.threads)
	}

	long := strings.Repeat("é", 3000)
	if _, err := bot.Send("chan2", long); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(fake.sent["chan2"][0]["content"].(string))); n != maxContent {
		t.Errorf("long text has %d characters", n)
	}
}
