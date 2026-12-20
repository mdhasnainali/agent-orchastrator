// Package claudecli is the only code that runs `claude`.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const MaxPromptBytes = 100 * 1024

// Spec is what the command builder needs. It does not know about task files.
type Spec struct {
	Name         string // session name, for new starts
	Prompt       string
	Model        string
	Effort       string
	Permission   string
	AllowedTools []string
	AddDirs      []string
	Isolate      bool
	Start        string // new | resume | fork
	BaseSession  string
	System       string // added to Claude's system prompt
}

// Session is one row of `claude agents --json`.
type Session struct {
	ID        string `json:"id"`
	PID       int    `json:"pid"`
	Cwd       string `json:"cwd"`
	Kind      string `json:"kind"`
	StartedAt int64  `json:"startedAt"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Status    string `json:"status"`
}

// ParseAgents reads the output of `claude agents --json`.
func ParseAgents(data []byte) ([]Session, error) {
	var s []Session
	return s, json.Unmarshal(data, &s)
}

// BuildArgs gives the argv (without the program name) for a background run.
// Every flag goes on every start, because resume does not restore some of them.
func BuildArgs(s Spec) ([]string, error) {
	if len(s.Prompt) > MaxPromptBytes {
		return nil, fmt.Errorf("prompt is %d bytes; the limit is %d", len(s.Prompt), MaxPromptBytes)
	}
	var a []string
	switch s.Start {
	case "resume", "fork":
		if s.BaseSession == "" {
			return nil, errors.New(s.Start + " needs a base session; this task has no earlier session")
		}
		a = []string{"--resume", s.BaseSession}
		if s.Start == "fork" {
			a = append(a, "--fork-session")
		}
		a = append(a, "--bg")
	default:
		a = []string{"--bg", "--name", s.Name}
	}
	add := func(flag, v string) {
		if v != "" {
			a = append(a, flag, v)
		}
	}
	add("--model", s.Model)
	add("--effort", s.Effort)
	add("--permission-mode", s.Permission)
	for _, d := range s.AddDirs {
		add("--add-dir", d)
	}
	add("--allowedTools", strings.Join(s.AllowedTools, ","))
	add("--append-system-prompt", s.System)
	if !s.Isolate {
		a = append(a, "--settings", `{"worktree":{"bgIsolation":"none"}}`)
	}
	// "--": list flags (--allowedTools, --add-dir) would take the prompt, and a prompt may start with "-".
	return append(a, "--", s.Prompt), nil
}

// Client runs the claude program.
type Client struct{ Path string }

func (c Client) bin() string {
	if c.Path != "" {
		return c.Path
	}
	return "claude"
}

// Env is the environment for claude: everything except ANTHROPIC_API_KEY.
func Env() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			out = append(out, kv)
		}
	}
	return out
}

func (c Client) cmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.bin(), args...)
	cmd.Dir = dir
	cmd.Env = Env()
	return cmd
}

func (c Client) output(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := c.cmd(ctx, dir, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("claude %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Agents lists all sessions.
func (c Client) Agents() ([]Session, error) {
	out, err := c.output("", "agents", "--json", "--all")
	if err != nil {
		return nil, err
	}
	return ParseAgents(out)
}

// NotTrusted reports whether err says that Claude Code does not trust the folder yet.
func NotTrusted(err error) bool { return err != nil && strings.Contains(err.Error(), "not trusted") }

// StartBackground runs `claude --bg ...` in dir.
func (c Client) StartBackground(dir string, s Spec) error {
	args, err := BuildArgs(s)
	if err != nil {
		return err
	}
	_, err = c.output(dir, args...)
	if err != nil {
		if NotTrusted(err) {
			err = fmt.Errorf("%w\nFix: open `claude` once in %s and accept the trust question", err, dir)
		}
		return err
	}
	return nil
}

// Logs returns the recent output of a background session, without color codes.
func (c Client) Logs(id string) (string, error) {
	out, err := c.output("", "logs", id)
	return ansi.Strip(string(out)), err
}

// Stop stops a session.
func (c Client) Stop(id string) error { _, err := c.output("", "stop", id); return err }

// Interactive returns a command that attaches (or resumes) with the real terminal.
func (c Client) Interactive(args ...string) *exec.Cmd {
	cmd := exec.Command(c.bin(), args...)
	cmd.Env = Env()
	return cmd
}

// Rm removes a finished session from Claude's list. The chat stays.
func (c Client) Rm(id string) error { _, err := c.output("", "rm", id); return err }

const improverText = "You improve prompts for a coding agent. Keep the user's goal and every constraint. " +
	"Make these explicit: the goal, where in the code to look, what not to change, and how to check that the work is done. " +
	"Do not add new requirements. Return only the improved prompt."

// OptimizeArgs is the argv of the prompt improver. The draft goes in on stdin.
func OptimizeArgs(model string) []string { return AskArgs(model, improverText) }

// AskArgs is the argv of a one-shot `claude -p` call: no tools, no saved session, no permission prompts.
func AskArgs(model, system string) []string {
	a := []string{"-p"}
	if model != "" {
		a = append(a, "--model", model)
	}
	return append(a, "--effort", "low", "--tools", "", "--no-session-persistence",
		"--permission-prompts", "none", "--system-prompt", system)
}

// Optimize asks Claude for a better version of a draft prompt.
func (c Client) Optimize(model, draft string) (string, error) {
	out, err := c.Ask(model, improverText, draft)
	if err != nil {
		return "", fmt.Errorf("optimize failed: %w", err)
	}
	return out, nil
}

// Ask sends input to a one-shot Claude call with its own system prompt and returns the answer.
func (c Client) Ask(model, system, input string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := c.cmd(ctx, "", AskArgs(model, system)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(input), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}
