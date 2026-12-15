// Package transcript reads what Claude Code keeps about a session in ~/.claude/projects/*/<id>.jsonl:
// the model, the token counts, the size of the context and the last reply.
package transcript

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Usage is what one session used. Tokens are summed over replies; one reply can sit on several lines of
// the file, so replies are counted once, by message id.
type Usage struct {
	Models                               []string // every model that answered, in order of first use
	Turns                                int      // replies
	ToolCalls                            int
	Input, Output, CacheRead, CacheWrite int
	Context                              int // tokens in the context at the last reply of the main chat
	First, Last                          time.Time
	Result                               string // text of the last reply that has text
}

// Total is every token the session used.
func (u Usage) Total() int { return u.Input + u.Output + u.CacheRead + u.CacheWrite }

// Window is the context window to measure against. The file does not say which window the session had,
// so it is 200k unless the context is already bigger, then 1M.
func (u Usage) Window() int {
	if u.Context > 200_000 {
		return 1_000_000
	}
	return 200_000
}

// Percent is how much of the window the context fills.
func (u Usage) Percent() int { return u.Context * 100 / u.Window() }

// Duration is the time from the first to the last line.
func (u Usage) Duration() time.Duration {
	if u.First.IsZero() || u.Last.Before(u.First) {
		return 0
	}
	return u.Last.Sub(u.First)
}

// Add folds the usage of another session in. Context is left alone: it belongs to one session.
func (u *Usage) Add(o Usage) {
	u.Turns += o.Turns
	u.ToolCalls += o.ToolCalls
	u.Input += o.Input
	u.Output += o.Output
	u.CacheRead += o.CacheRead
	u.CacheWrite += o.CacheWrite
	for _, m := range o.Models {
		found := false
		for _, x := range u.Models {
			found = found || x == m
		}
		if !found {
			u.Models = append(u.Models, m)
		}
	}
}

type reply struct {
	model                                string
	input, output, cacheRead, cacheWrite int
	side                                 bool
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type line struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Side      bool   `json:"isSidechain"`
	Message   struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input      int `json:"input_tokens"`
			Output     int `json:"output_tokens"`
			CacheRead  int `json:"cache_read_input_tokens"`
			CacheWrite int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// Parse reads a transcript.
func Parse(r io.Reader) (Usage, error) {
	var u Usage
	var order []string
	replies := map[string]*reply{}
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		raw, err := br.ReadBytes('\n')
		var l line
		if len(raw) > 0 && json.Unmarshal(raw, &l) == nil {
			u.take(l, &order, replies)
		}
		if err != nil {
			if err != io.EOF {
				return u, err
			}
			break
		}
	}
	for _, id := range order {
		p := replies[id]
		u.Input, u.Output, u.CacheRead, u.CacheWrite = u.Input+p.input, u.Output+p.output, u.CacheRead+p.cacheRead, u.CacheWrite+p.cacheWrite
		u.Add(Usage{Models: []string{p.model}})
		if !p.side {
			u.Context = p.input + p.cacheRead + p.cacheWrite
		}
	}
	u.Turns = len(order)
	return u, nil
}

func (u *Usage) take(l line, order *[]string, replies map[string]*reply) {
	if t, err := time.Parse(time.RFC3339, l.Timestamp); err == nil {
		if u.First.IsZero() || t.Before(u.First) {
			u.First = t
		}
		if t.After(u.Last) {
			u.Last = t
		}
	}
	if l.Type != "assistant" || l.Message.Usage == nil {
		return
	}
	var blocks []block
	_ = json.Unmarshal(l.Message.Content, &blocks) // a string body is not a reply with tools
	for _, b := range blocks {
		switch {
		case b.Type == "tool_use":
			u.ToolCalls++
		case b.Type == "text" && strings.TrimSpace(b.Text) != "" && !l.Side:
			u.Result = strings.TrimSpace(b.Text)
		}
	}
	id := l.Message.ID
	if id == "" {
		id = "line-" + l.Timestamp
	}
	if replies[id] == nil {
		*order = append(*order, id)
	}
	use := l.Message.Usage
	replies[id] = &reply{l.Message.Model, use.Input, use.Output, use.CacheRead, use.CacheWrite, l.Side} // the last line of a reply has the final counts
}

// Dir is the folder with the projects of Claude Code.
func Dir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "projects")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// Reader finds and parses transcripts. It keeps the answer of a file until the file changes.
type Reader struct {
	Dir  string
	mu   sync.Mutex
	seen map[string]cached
}

type cached struct {
	size  int64
	mtime time.Time
	use   Usage
}

// NewReader reads from the usual folder.
func NewReader() *Reader { return &Reader{Dir: Dir(), seen: map[string]cached{}} }

// Get is the usage of a session. It is an error when Claude has no file for it.
func (r *Reader) Get(sessionID string) (Usage, error) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\*?[`) {
		return Usage{}, errors.New("bad session id")
	}
	files, _ := filepath.Glob(filepath.Join(r.Dir, "*", sessionID+".jsonl"))
	if len(files) == 0 {
		return Usage{}, os.ErrNotExist
	}
	st, err := os.Stat(files[0])
	if err != nil {
		return Usage{}, err
	}
	r.mu.Lock()
	c, ok := r.seen[sessionID]
	r.mu.Unlock()
	if ok && c.size == st.Size() && c.mtime.Equal(st.ModTime()) {
		return c.use, nil
	}
	f, err := os.Open(files[0])
	if err != nil {
		return Usage{}, err
	}
	defer f.Close()
	use, err := Parse(f)
	if err != nil {
		return Usage{}, err
	}
	r.mu.Lock()
	r.seen[sessionID] = cached{st.Size(), st.ModTime(), use}
	r.mu.Unlock()
	return use, nil
}
