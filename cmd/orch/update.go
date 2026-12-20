package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"orch/internal/config"
	"orch/internal/sched"
	"orch/internal/update"
)

// version is set by the release build: -ldflags "-X main.version=v1.2.3". A source build says "dev".
var version = "dev"

func updateCmd() *cobra.Command {
	var check bool
	c := &cobra.Command{Use: "update", Short: "Install the newest release of orch", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			latest, err := update.Latest()
			if err != nil {
				return fmt.Errorf("check for updates: %w", err)
			}
			if version != "dev" && !update.Newer(latest, version) {
				fmt.Printf("orch %s is the newest version.\n", version)
				return nil
			}
			if check {
				fmt.Printf("orch %s is out (you have %s). Run: orch update\n", latest, version)
				return nil
			}
			path, err := update.Install(latest)
			if err != nil {
				return err
			}
			fmt.Printf("Updated %s from %s to %s.\n", path, version, latest)
			switch done, err := sched.Restart(runtime.GOOS); {
			case err != nil:
				fmt.Printf("Could not restart the scheduler (%v). Run: orch daemon install\n", err)
			case done:
				fmt.Println("Restarted the scheduler: it runs the new version now. Running Claude sessions keep running.")
			case sched.Running():
				fmt.Println("A scheduler you started by hand still runs the old version. Stop it (ctrl+c), then run: orch daemon")
			}
			return nil
		}}
	c.Flags().BoolVar(&check, "check", false, "only say if a newer version exists")
	return c
}

// updateNotice returns a one-line hint when a newer release exists. It asks GitHub at most once a day.
func updateNotice() string {
	if version == "dev" || os.Getenv("ORCH_NO_UPDATE_CHECK") != "" || !term.IsTerminal(os.Stderr.Fd()) ||
		(len(os.Args) > 1 && os.Args[1] == "update") {
		return ""
	}
	latest, err := update.Cached(filepath.Join(config.DataDir(), "latest-version"))
	if err != nil || !update.Newer(latest, version) {
		return ""
	}
	return fmt.Sprintf("orch %s is out (you have %s). Run: orch update", latest, version)
}
