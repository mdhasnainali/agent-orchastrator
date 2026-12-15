package tui

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestSplitDetach(t *testing.T) {
	cases := []struct {
		in, send string
		stop     bool
	}{
		{"hello", "hello", false},
		{"ab\x1dcd", "ab", true},
		{"ab\x1azz", "ab", true},
		{"x\x1b[122;5uy", "x", true},
		{"\x1b[93;5u", "", true},
		{"x\x1b[27;5;93~", "x", true},
		{"\x1b[A\x1b[B", "\x1b[A\x1b[B", false}, // arrows pass through
	}
	for _, c := range cases {
		send, stop := splitDetach([]byte(c.in))
		if string(send) != c.send || stop != c.stop {
			t.Errorf("%q: got %q %v, want %q %v", c.in, send, stop, c.send, c.stop)
		}
	}
}

// The relay runs the program on its own pty; a detach key ends it and returns at once. Keys before it reach the program.
func TestAttachDetachKeys(t *testing.T) {
	for _, key := range []string{"\x1d", "\x1a"} {
		user, tty, err := pty.Open() // user is "the person at the keyboard", tty is orch's terminal
		if err != nil {
			t.Skip("no pty here:", err)
		}
		// The program prints what it reads, like an attached chat would show your typing.
		ac := &attachCmd{cmd: exec.Command("sh", "-c", "echo ready; while read -r l; do echo got:$l; done; sleep 30")}
		ac.SetStdin(tty)
		ac.SetStdout(tty)
		ac.SetStderr(tty)
		out := &syncBuf{}
		go func() { _, _ = io.Copy(out, user) }()
		done := make(chan error, 1)
		go func() { done <- ac.Run() }()
		waitFor(t, out, "ready")
		user.Write([]byte("hi\r"))
		waitFor(t, out, "got:hi")
		start := time.Now()
		user.Write([]byte(key))
		select {
		case err := <-done:
			if err != nil || !ac.detached {
				t.Errorf("key %q: err=%v detached=%v", key, err, ac.detached)
			}
			if time.Since(start) > 3*time.Second {
				t.Errorf("key %q: detach took %v", key, time.Since(start))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("key %q did not detach", key)
		}
		if ac.cmd.ProcessState == nil || ac.cmd.ProcessState.Success() {
			t.Errorf("the attach program must be ended by the detach, state=%v", ac.cmd.ProcessState)
		}
		waitFor(t, out, "\x1b[?25h") // the terminal modes are reset after a detach; the copy to out may lag
		user.Close()
		tty.Close()
	}
}

// A program that ends by itself returns its own result, with no detach.
func TestAttachProgramEndsByItself(t *testing.T) {
	user, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pty here:", err)
	}
	defer user.Close()
	defer tty.Close()
	go func() { _, _ = io.Copy(io.Discard, user) }()
	ac := &attachCmd{cmd: exec.Command("sh", "-c", "exit 3")}
	ac.SetStdin(tty)
	ac.SetStdout(tty)
	if err := ac.Run(); err == nil || ac.detached {
		t.Errorf("err=%v detached=%v, want the exit error and no detach", err, ac.detached)
	}
}

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}
func (b *syncBuf) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buf.String() }

func waitFor(t *testing.T, b *syncBuf, want string) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(b.String(), want) {
			return
		}
	}
	t.Fatalf("waited for %q, got %q", want, b.String())
}
