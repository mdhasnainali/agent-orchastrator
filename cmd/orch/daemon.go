package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"orch/internal/chat"
	"orch/internal/config"
	"orch/internal/discord"
	"orch/internal/sched"
)

func daemonCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "daemon", Short: "Run the scheduler in the foreground", Args: cobra.NoArgs, RunE: runDaemon}
	cmd.AddCommand(
		&cobra.Command{Use: "install", Short: "Write the service file for this system", Args: cobra.NoArgs, RunE: installDaemon},
		&cobra.Command{Use: "uninstall", Short: "Remove the service file", Args: cobra.NoArgs, RunE: uninstallDaemon},
		&cobra.Command{Use: "status", Short: "Show whether the scheduler is running", Args: cobra.NoArgs, RunE: statusDaemon},
	)
	return cmd
}

func runDaemon(*cobra.Command, []string) error {
	r, err := load()
	if err != nil {
		return err
	}
	lock, err := sched.Lock(sched.LockPath())
	if err != nil {
		return fmt.Errorf("another orch daemon is already running (lock: %s)", sched.LockPath())
	}
	defer lock.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintln(os.Stderr, "orch daemon started. It checks every 30 seconds. Stop it with ctrl+c.")
	d := sched.New(r)
	d.Reload = config.Load
	bot, err := discord.Open(r.Cfg.Discord)
	if err != nil {
		return err
	}
	if bot != nil {
		bot.Log = d.Log
		bot.Start(ctx)
		d.Discord = bot
		listener := &chat.Chat{Bot: bot, Load: config.Load, Log: d.Log}
		go listener.Loop(ctx)
		fmt.Fprintln(os.Stderr, "Discord is on. Task news goes to each task's thread, and your messages are read every 5 seconds.")
	}
	d.Loop(ctx)
	return nil
}

func installDaemon(*cobra.Command, []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("claude"); err != nil {
		return fmt.Errorf("claude is not on your PATH, so the service could not find it either")
	}
	file := sched.ServicePath()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	text := sched.ServiceFile(runtime.GOOS, exe, os.Getenv("PATH"), os.Getenv("CLAUDE_CONFIG_DIR"))
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		return err
	}
	fmt.Println("wrote", file)
	fmt.Println("Your PATH and CLAUDE_CONFIG_DIR are saved in it. Run this again if you change them.")
	fmt.Println("Start it:", sched.StartHint(runtime.GOOS, file))
	return nil
}

func uninstallDaemon(*cobra.Command, []string) error {
	file := sched.ServicePath()
	fmt.Println("Stop it first:", sched.StopHint(runtime.GOOS, file))
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("removed", file)
	return nil
}

func statusDaemon(*cobra.Command, []string) error {
	state := "not running"
	if sched.Running() {
		state = "running"
	}
	_, err := os.Stat(sched.ServicePath())
	fmt.Printf("daemon: %s\nservice file: %s (installed: %v)\n", state, sched.ServicePath(), err == nil)
	return nil
}

// findIn looks for a program in a PATH string, like a service manager would.
func findIn(path, name string) string {
	for _, dir := range strings.Split(path, string(os.PathListSeparator)) {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// checkService runs `claude --version` with the PATH saved in the service file.
func checkService() (ok bool, msg string) {
	data, err := os.ReadFile(sched.ServicePath())
	if err != nil {
		return true, "no service file (run `orch daemon install` to start the scheduler at login)"
	}
	saved := sched.SavedPath(string(data))
	bin := findIn(saved, "claude")
	if bin == "" {
		return false, "service PATH cannot find claude. Run `orch daemon install` again."
	}
	cmd := exec.Command(bin, "--version")
	cmd.Env = []string{"PATH=" + saved, "HOME=" + os.Getenv("HOME")}
	if out, err := cmd.Output(); err != nil {
		return false, "claude --version fails with the service PATH: " + err.Error()
	} else {
		return true, "claude works with the service PATH: " + strings.TrimSpace(string(out))
	}
}
