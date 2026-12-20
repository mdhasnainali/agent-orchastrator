package sched

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ServicePath is where the service file goes on this system.
func ServicePath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "dev.orch.daemon.plist")
	}
	return filepath.Join(home, ".config", "systemd", "user", "orch.service")
}

// ServiceFile makes the service file text. It saves PATH and CLAUDE_CONFIG_DIR, because
// service managers start programs with a tiny PATH. The service must kill only its main
// process, or a restart would stop every running Claude session.
func ServiceFile(goos, exe, path, claudeDir string) string {
	if goos == "darwin" {
		env := fmt.Sprintf("<key>PATH</key><string>%s</string>", xmlEscape(path))
		if claudeDir != "" {
			env += fmt.Sprintf("<key>CLAUDE_CONFIG_DIR</key><string>%s</string>", xmlEscape(claudeDir))
		}
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>dev.orch.daemon</string>
<key>ProgramArguments</key><array><string>` + xmlEscape(exe) + `</string><string>daemon</string></array>
<key>EnvironmentVariables</key><dict>` + env + `</dict>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
<key>AbandonProcessGroup</key><true/>
</dict></plist>
`
	}
	s := "[Unit]\nDescription=orch scheduler\n\n[Service]\nExecStart=" + exe + " daemon\nEnvironment=\"PATH=" + path + "\"\n"
	if claudeDir != "" {
		s += "Environment=\"CLAUDE_CONFIG_DIR=" + claudeDir + "\"\n"
	}
	return s + "KillMode=process\nRestart=on-failure\n\n[Install]\nWantedBy=default.target\n"
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// StartHint is the command that starts the installed service.
func StartHint(goos, file string) string {
	if goos == "darwin" {
		return "launchctl bootstrap gui/$(id -u) " + file
	}
	return "systemctl --user daemon-reload && systemctl --user enable --now orch"
}

// StopHint is the command that stops it.
func StopHint(goos, file string) string {
	if goos == "darwin" {
		return "launchctl bootout gui/$(id -u) " + file
	}
	return "systemctl --user disable --now orch"
}

// SavedPath reads the PATH line back from a service file.
func SavedPath(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if _, v, ok := strings.Cut(line, "PATH="); ok && strings.Contains(line, "Environment") {
			return strings.Trim(v, `"`)
		}
		if strings.Contains(line, "<key>PATH</key>") {
			v := strings.SplitN(line, "<string>", 2)
			if len(v) == 2 {
				return strings.SplitN(v[1], "</string>", 2)[0]
			}
		}
	}
	return ""
}

// Restart restarts the scheduler service when it runs, so it uses a new binary. It reports whether it did.
// Running Claude sessions keep running: the service stops only its own process (see ServiceFile).
func Restart(goos string) (bool, error) {
	if goos == "darwin" {
		label := fmt.Sprintf("gui/%d/dev.orch.daemon", os.Getuid())
		if exec.Command("launchctl", "print", label).Run() != nil {
			return false, nil
		}
		out, err := exec.Command("launchctl", "kickstart", "-k", label).CombinedOutput()
		return err == nil, wrap(err, out)
	}
	if exec.Command("systemctl", "--user", "is-active", "--quiet", "orch").Run() != nil {
		return false, nil
	}
	out, err := exec.Command("systemctl", "--user", "restart", "orch").CombinedOutput()
	return err == nil, wrap(err, out)
}

func wrap(err error, out []byte) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
}
