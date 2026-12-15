package tui

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/muesli/cancelreader"
)

// detachKeys end an attach and bring you back to orch: ctrl+] and ctrl+z. Each is listed as a plain byte
// and in the kitty and xterm key formats, because Claude Code may turn those on.
var detachKeys = [][]byte{
	{0x1d}, []byte("\x1b[93;5u"), []byte("\x1b[93;5:1u"), []byte("\x1b[27;5;93~"),
	{0x1a}, []byte("\x1b[122;5u"), []byte("\x1b[122;5:1u"), []byte("\x1b[27;5;122~"),
}

// resetModes turns off what a program that was cut off may have left on: keyboard protocol, mouse,
// bracketed paste, focus events, a hidden cursor and the alternate screen.
const resetModes = "\x1b[=0;1u\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[?1004l\x1b[?25h\x1b[?1049l"

// splitDetach returns the keys before the first detach key, and whether there was one.
func splitDetach(b []byte) ([]byte, bool) {
	cut := -1
	for _, k := range detachKeys {
		if i := bytes.Index(b, k); i >= 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	if cut < 0 {
		return b, false
	}
	return b[:cut], true
}

// attachCmd runs `claude attach` (or `claude --resume`) in a pseudo-terminal and copies keys and screen
// through, so orch sees the detach keys. Detach ends only the attach program: a background session keeps
// running. It is a tea.ExecCommand.
type attachCmd struct {
	cmd      *exec.Cmd
	in       io.Reader
	out, err io.Writer
	detached bool
}

func (c *attachCmd) SetStdin(r io.Reader)  { c.in = r }
func (c *attachCmd) SetStdout(w io.Writer) { c.out = w }
func (c *attachCmd) SetStderr(w io.Writer) { c.err = w }

func (c *attachCmd) Run() error {
	in, ok := c.in.(*os.File)
	if !ok || !term.IsTerminal(in.Fd()) { // no terminal to relay: run it plainly
		c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = c.in, c.out, c.err
		return c.cmd.Run()
	}
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return err
	}
	defer term.Restore(in.Fd(), state)
	size, _ := pty.GetsizeFull(in)
	ptmx, err := pty.StartWithSize(c.cmd, size)
	if err != nil {
		return err
	}
	defer ptmx.Close()

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer func() { signal.Stop(winch); close(winch) }()
	go func() {
		for range winch {
			if size, err := pty.GetsizeFull(in); err == nil {
				_ = pty.Setsize(ptmx, size)
			}
		}
	}()

	// cancelreader, so no read of the keyboard is left waiting after we return: orch reads it again then.
	keys, err := cancelreader.NewReader(in)
	if err != nil {
		return err
	}
	defer keys.Close()
	detach := make(chan struct{})
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := keys.Read(buf)
			if n > 0 {
				send, stop := splitDetach(buf[:n])
				_, _ = ptmx.Write(send)
				if stop {
					close(detach)
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	screen := make(chan struct{})
	go func() { _, _ = io.Copy(c.out, ptmx); close(screen) }()
	done := make(chan error, 1)
	go func() { done <- c.cmd.Wait() }()

	select {
	case err = <-done:
	case <-detach:
		c.detached, err = true, nil
		_ = c.cmd.Process.Signal(syscall.SIGHUP) // what a closed terminal sends
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = c.cmd.Process.Kill()
			<-done
		}
	}
	keys.Cancel()
	select { // let the last screen output through, then stop the copy
	case <-screen:
	case <-time.After(300 * time.Millisecond):
	}
	ptmx.Close()
	select { // a closed pty does not stop a read on macOS, so do not wait long
	case <-screen:
	case <-time.After(time.Second):
	}
	_, _ = io.WriteString(c.out, resetModes)
	return err
}
