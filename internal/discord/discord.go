// Package discord posts task news to Discord: a channel per project and per goal, with a thread per task
// (per session, for a goal), and the default channel for the rest.
// The rules are in docs/08-goals-and-discord.md.
package discord

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orch/internal/config"
	"orch/internal/task"
)

const (
	API        = "https://discord.com/api/v10"
	maxContent = 2000 // characters in one message
	publicType = 11   // PUBLIC_THREAD
	archiveMin = 10080
)

// ErrNotFound is a 404: the channel or thread is gone, or the bot cannot see it.
var ErrNotFound = errors.New("discord: not found")

// Bot sends messages. Post queues them; one worker sends them in order, so a slow Discord never blocks the caller.
type Bot struct {
	Token string
	API   string
	State string // JSON file: the thread of each task, and the last message read per channel
	HTTP  *http.Client
	Log   func(format string, args ...any)
	queue chan post
	mu    sync.Mutex
}

type post struct {
	to   To
	text string
}

// To says where a message goes. Route makes it.
type To struct {
	Channel    string // a channel id; "" makes the channel Name in Guild once, kept under the key Own
	Guild      string
	Own        string // "project:<name>" or "goal:<task id>"
	Name       string
	Thread     string // the key of the thread; "" posts in the channel itself
	ThreadName string
	Task       string // a reply here goes to this task
	Session    string // and to this session; "" means the task's last session
}

// thread is a thread orch made. Channel is kept so a task that moves to another channel gets a new thread.
type thread struct {
	Channel string    `json:"channel"`
	Thread  string    `json:"thread"`
	Task    string    `json:"task,omitempty"`    // "" in old files: the key is the task id
	Session string    `json:"session,omitempty"` // a goal session's own thread
	Made    time.Time `json:"made,omitzero"`
}

// Thread is a thread to read replies from.
type Thread struct {
	ID, Task, Session string
	Made              time.Time
}

// Route says where news of run r of task t goes (r may be nil). A goal gets its own channel with one thread
// per session; a project its own channel with one thread per task; other tasks a thread in the default channel.
// A channel is made only when guild_id is set; a project's discord_channel wins.
func Route(cfg config.Config, t task.Task, r *task.Run) To {
	d := cfg.Discord
	to := To{Channel: d.DefaultChannel, Thread: t.ID, ThreadName: t.ID + " · " + t.Title, Task: t.ID}
	switch p, ok := cfg.Projects[t.Project]; {
	case t.Tutor() && d.GuildID != "": // a plan shares its goal's channel
		id, title := t.ID, t.Title
		if t.Kind == "plan" && t.Goal != "" {
			id, title = t.Goal, strings.TrimPrefix(title, "Plan · ")
		}
		to = To{Guild: d.GuildID, Own: "goal:" + id, Name: task.Slug(title), Task: t.ID}
		if r != nil && r.SessionID != "" {
			at, _ := time.Parse(time.RFC3339, r.At)
			to.Thread, to.Session = t.ID+"/"+r.SessionID, r.SessionID
			to.ThreadName = fmt.Sprintf("Run %d · %s", r.Run, at.Local().Format("Mon 2 Jan"))
		}
	case ok && p.DiscordChannel != "":
		to.Channel = p.DiscordChannel
	case ok && d.GuildID != "":
		to.Channel, to.Guild, to.Own, to.Name = "", d.GuildID, "project:"+t.Project, task.Slug(t.Project)
	}
	return to
}

type state struct {
	Threads  map[string]thread `json:"threads"`  // thread key (task id, or task id/session for a goal) -> its thread
	Channels map[string]string `json:"channels"` // "project:<name>" or "goal:<task id>" -> the channel orch made
	Cursors  map[string]string `json:"cursors"`  // channel or thread id -> the newest message id already read
	Last     map[string]string `json:"last"`     // task id -> hash of the last message sent to its thread
}

// Message is one Discord message, as far as orch needs it.
type Message struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Author  struct {
		ID  string `json:"id"`
		Bot bool   `json:"bot"`
	} `json:"author"`
}

// Open reads the token. It returns nil, nil when Discord is not set up.
func Open(cfg config.Discord) (*Bot, error) {
	if cfg.TokenFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("discord token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return nil, fmt.Errorf("discord token: %s is empty", cfg.TokenFile)
	}
	api := API
	if v := os.Getenv("ORCH_DISCORD_API"); v != "" { // a fake server, for end-to-end tests
		api = v
	}
	return &Bot{Token: token, API: api, State: filepath.Join(config.DataDir(), "discord.json"),
		HTTP: &http.Client{Timeout: 15 * time.Second}, Log: func(string, ...any) {}}, nil
}

// Start runs the sender until ctx ends.
func (b *Bot) Start(ctx context.Context) {
	b.queue = make(chan post, 100)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-b.queue:
				if err := b.Deliver(p.to, p.text); err != nil {
					b.Log("discord: %s: %v", p.to.Task, err)
				}
			}
		}
	}()
}

// Post queues text for to. A place with no channel and no server sends nothing.
func (b *Bot) Post(to To, text string) {
	if b == nil || to.Channel == "" && to.Guild == "" {
		return
	}
	select {
	case b.queue <- post{to, text}:
	default:
		b.Log("discord: queue full, dropped a message for %s", to.Task)
	}
}

// Deliver sends text to to now. It makes the channel and the thread when they are missing or were deleted.
func (b *Bot) Deliver(to To, text string) error {
	for try := 0; try < 2; try++ {
		id, err := b.channelOf(to)
		if err == nil && to.Thread != "" {
			id, err = b.threadOf(id, to)
		}
		if err == nil {
			var msg string
			if msg, err = b.Send(id, text); err == nil {
				b.startCursor(id, msg) // a reply that comes before the first poll is still read
				b.remember(to.Task, text)
			}
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		b.forget(to) // deleted by hand: the next try makes a new one
	}
	return ErrNotFound
}

// channelOf is the channel id of to, made on the server when orch has none yet.
func (b *Bot) channelOf(to To) (string, error) {
	if to.Channel != "" {
		return to.Channel, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.load()
	if id := st.Channels[to.Own]; id != "" {
		return id, nil
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := b.call("POST", "/guilds/"+to.Guild+"/channels", map[string]any{"name": to.Name, "type": 0}, &out); err != nil {
		return "", fmt.Errorf("make channel %s (the bot needs Manage Channels): %w", to.Name, err)
	}
	st.Channels[to.Own] = out.ID
	return out.ID, b.save(st)
}

// Send posts text and returns the id of its last message. Text over Discord's limit goes as several messages,
// in order (see Chunks). Mentions never ping anyone.
func (b *Bot) Send(channel, text string) (string, error) {
	id := ""
	for _, part := range Chunks(text, maxContent) {
		var out struct {
			ID string `json:"id"`
		}
		err := b.call("POST", "/channels/"+channel+"/messages",
			map[string]any{"content": part, "allowed_mentions": map[string]any{"parse": []string{}}}, &out)
		if err != nil {
			return id, err
		}
		id = out.ID
	}
	return id, nil
}

func (b *Bot) threadOf(channel string, to To) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.load()
	if th, ok := st.Threads[to.Thread]; ok && th.Channel == channel {
		return th.Thread, nil
	}
	name := []rune(to.ThreadName)
	if len(name) > 100 {
		name = name[:100]
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := b.call("POST", "/channels/"+channel+"/threads",
		map[string]any{"name": string(name), "type": publicType, "auto_archive_duration": archiveMin}, &out); err != nil {
		return "", fmt.Errorf("make thread in channel %s: %w", channel, err)
	}
	st.Threads[to.Thread] = thread{channel, out.ID, to.Task, to.Session, time.Now()}
	return out.ID, b.save(st)
}

// forget drops the thread of to, and the channel orch made for it: one of them was deleted by hand.
// shortcut: it cannot tell which one is gone, so a deleted thread also costs a new channel lookup; fine while rare.
func (b *Bot) forget(to To) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.load()
	if to.Thread != "" {
		delete(st.Threads, to.Thread)
	}
	if to.Thread == "" || to.Own != "" && !b.exists(st.Channels[to.Own]) {
		delete(st.Channels, to.Own)
	}
	b.save(st)
}

// exists asks Discord whether a channel is still there. Callers hold b.mu.
func (b *Bot) exists(channel string) bool {
	return channel != "" && !errors.Is(b.call("GET", "/channels/"+channel, nil, &struct{}{}), ErrNotFound)
}

// Threads lists the threads orch made, to read replies from.
func (b *Bot) Threads() []Thread {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Thread
	for key, th := range b.load().Threads {
		t := Thread{ID: th.Thread, Task: th.Task, Session: th.Session, Made: th.Made}
		if t.Task == "" {
			t.Task = key
		}
		out = append(out, t)
	}
	return out
}

// Made maps "project:<name>" and "goal:<task id>" to the channels orch made.
func (b *Bot) Made() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.load().Channels
}

// Poll returns the messages that came after the last call, oldest first. The first call on a channel only
// marks where reading starts, so old messages are never acted on.
func (b *Bot) Poll(channel string) ([]Message, error) {
	b.mu.Lock()
	after, ok := b.load().Cursors[channel]
	b.mu.Unlock()
	query := "?limit=100&after=" + after
	if !ok {
		query = "?limit=1"
	}
	var msgs []Message
	if err := b.call("GET", "/channels/"+channel+"/messages"+query, nil, &msgs); err != nil {
		return nil, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 { // Discord gives newest first
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	newest := after
	if len(msgs) > 0 {
		newest = msgs[len(msgs)-1].ID
	} else if !ok {
		newest = "0"
	}
	b.mu.Lock()
	st := b.load()
	st.Cursors[channel] = newest
	err := b.save(st)
	b.mu.Unlock()
	if !ok {
		return nil, err
	}
	return msgs, err
}

func (b *Bot) startCursor(channel, msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.load()
	if _, ok := st.Cursors[channel]; !ok && msg != "" {
		st.Cursors[channel] = msg
		b.save(st)
	}
}

// Sent reports whether text was the last message sent to the thread of task id.
func (b *Bot) Sent(id, text string) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.load().Last[id] == hash(text)
}

func (b *Bot) remember(id, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.load()
	st.Last[id] = hash(text)
	if err := b.save(st); err != nil {
		b.Log("discord: %v", err)
	}
}

func hash(text string) string { sum := sha256.Sum256([]byte(text)); return hex.EncodeToString(sum[:8]) }

func (b *Bot) load() state {
	st := state{}
	if data, err := os.ReadFile(b.State); err == nil {
		json.Unmarshal(data, &st)
	}
	if st.Threads == nil {
		st.Threads = map[string]thread{}
	}
	if st.Channels == nil {
		st.Channels = map[string]string{}
	}
	if st.Cursors == nil {
		st.Cursors = map[string]string{}
	}
	if st.Last == nil {
		st.Last = map[string]string{}
	}
	return st
}

func (b *Bot) save(st state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(b.State), 0o755); err != nil {
		return err
	}
	tmp := b.State + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.State)
}

// call sends one request. On 429 it waits as long as Discord says (at most 30 s) and tries again, up to 3 times.
func (b *Bot) call(method, path string, body, out any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for try := 0; ; try++ {
		req, err := http.NewRequest(method, b.API+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+b.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "DiscordBot (orch, 1)")
		resp, err := b.HTTP.Do(req)
		if err != nil {
			return err
		}
		reply, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusTooManyRequests && try < 3:
			var limit struct {
				RetryAfter float64 `json:"retry_after"`
			}
			json.Unmarshal(reply, &limit)
			time.Sleep(min(time.Duration(limit.RetryAfter*float64(time.Second)), 30*time.Second))
			continue
		case resp.StatusCode == http.StatusNotFound:
			return ErrNotFound
		case resp.StatusCode >= 300:
			return fmt.Errorf("discord %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(reply)))
		}
		if out != nil {
			return json.Unmarshal(reply, out)
		}
		return nil
	}
}
