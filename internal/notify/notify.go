// Package notify sends a desktop notification: notify-send on Linux, osascript on macOS.
package notify

import (
	"os"
	"os/exec"
	"runtime"
)

// Send shows a notification. Without a tool it rings the terminal bell.
// Text goes as arguments, never into script text, so task titles cannot inject commands.
func Send(title, body string) {
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "darwin":
		cmd = exec.Command("osascript", "-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, body)
	default:
		if path, err := exec.LookPath("notify-send"); err == nil {
			cmd = exec.Command(path, "--", title, body)
		}
	}
	if cmd == nil || cmd.Start() != nil {
		os.Stderr.WriteString("\a")
		return
	}
	go cmd.Wait()
}
