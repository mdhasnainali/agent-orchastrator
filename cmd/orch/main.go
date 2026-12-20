package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	_ "time/tzdata"

	"orch/internal/config"
	"orch/internal/runner"
	"orch/internal/task"
	"orch/internal/tui"
)

func main() {
	notice := make(chan string, 1)
	go func() { notice <- updateNotice() }() // runs while the command runs
	err := root().Execute()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	if msg := <-notice; msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
	if err != nil {
		os.Exit(1)
	}
}

func load() (runner.Runner, error) {
	cfg, err := config.Load()
	if err != nil {
		return runner.Runner{}, fmt.Errorf("%s: %w", config.Path(), err)
	}
	return runner.New(cfg), nil
}

// withTask loads the runner and the task named by args[0].
func withTask(fn func(r runner.Runner, t task.Task, args []string) error) func(*cobra.Command, []string) error {
	return func(_ *cobra.Command, args []string) error {
		r, err := load()
		if err != nil {
			return err
		}
		t, err := r.Store.Get(args[0])
		if err != nil {
			return err
		}
		return fn(r, t, args[1:])
	}
}

func runArg(args []string) (int, error) {
	if len(args) == 0 {
		return 0, nil
	}
	return strconv.Atoi(args[0])
}

func root() *cobra.Command {
	cmd := &cobra.Command{Use: "orch", Short: "Task manager for Claude Code background sessions", Version: version, SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return openTUI(nil, false) }}
	taskCmd := &cobra.Command{Use: "task", Short: "Create, edit and list tasks"}
	taskCmd.AddCommand(
		&cobra.Command{Use: "new", Short: "Open the form for a new task", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
			return openTUI(&task.Task{}, true)
		}},
		&cobra.Command{Use: "edit <id>", Short: "Edit a task in the form", Args: cobra.ExactArgs(1),
			RunE: withTask(func(_ runner.Runner, t task.Task, _ []string) error { return openTUI(&t, true) })},
		&cobra.Command{Use: "ls", Short: "List tasks", Args: cobra.NoArgs, RunE: listTasks},
		rmCmd(),
	)
	cmd.AddCommand(taskCmd,
		&cobra.Command{Use: "run <id>", Short: "Run the task now", Args: cobra.ExactArgs(1),
			RunE: withTask(func(r runner.Runner, t task.Task, _ []string) error { return runNow(r, t) })},
		&cobra.Command{Use: "sessions <id>", Short: "List all sessions of a task", Args: cobra.ExactArgs(1), RunE: withTask(sessions)},
		&cobra.Command{Use: "open <id> [run]", Short: "Attach to a session of the task", Args: cobra.RangeArgs(1, 2), RunE: withTask(open)},
		&cobra.Command{Use: "logs <id> [run]", Short: "Print recent output of a session", Args: cobra.RangeArgs(1, 2), RunE: withTask(logs)},
		&cobra.Command{Use: "stop <id> [run]", Short: "Stop a session", Args: cobra.RangeArgs(1, 2), RunE: withTask(stop)},
		&cobra.Command{Use: "ls", Short: "List all Claude sessions, joined to tasks", Args: cobra.NoArgs, RunE: lsAll},
		demoCmd(),
		daemonCmd(),
		templateCmd(),
		goalCmd(),
		configCmd(),
		discordCmd(),
		updateCmd(),
		&cobra.Command{Use: "doctor", Short: "Check the setup", Args: cobra.NoArgs, RunE: doctor},
	)
	return cmd
}

func rmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{Use: "rm <id>", Short: "Delete a task for good: stop its sessions, remove its file, runs and reports (a goal takes its plan task)",
		Args: cobra.ExactArgs(1), RunE: withTask(func(r runner.Runner, t task.Task, _ []string) error {
			if !yes {
				fmt.Printf("Delete %s · %s for good? This cannot be undone. [y/N] ", t.ID, t.Title)
				var answer string
				fmt.Scanln(&answer)
				if !strings.EqualFold(strings.TrimSpace(answer), "y") {
					return fmt.Errorf("not deleted")
				}
			}
			kept, err := r.Delete(t)
			if err != nil {
				return err
			}
			fmt.Println("Deleted", t.ID)
			if kept > 0 {
				fmt.Printf("Claude kept %d session(s): their worktree has unpushed work. See: claude agents\n", kept)
			}
			return nil
		})}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	return cmd
}

func runNow(r runner.Runner, t task.Task) error {
	run, err := r.Run(t, "manual")
	if err != nil {
		return err
	}
	fmt.Printf("started %s run %d, session %s\nWatch it: orch logs %s %d    Attach: orch open %s %d\n",
		t.ID, run.Run, run.ShortID, t.ID, run.Run, t.ID, run.Run)
	return nil
}

// openTUI runs the app. With open set it starts on the task form; only quits when the form is done.
func openTUI(open *task.Task, only bool) error {
	r, err := load()
	if err != nil {
		return err
	}
	p := tea.NewProgram(tui.NewLive(tui.Live{R: r, Open: open, Only: only, OnDone: func(msg string) { done = msg }}))
	if stop, err := tui.WatchDir(r.Cfg.TasksDir, p.Send); err == nil { // reload at once when a task file changes
		defer stop()
	}
	_, err = p.Run()
	if done != "" {
		fmt.Println(done)
	}
	return err
}

var done string // the result line of `orch task new`, printed after the screen closes

func configCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Show where config.yaml is", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { fmt.Println(config.Path()); return nil }}
	cmd.AddCommand(&cobra.Command{Use: "init", Short: "Write a config.yaml with the defaults and a note on each setting (never overwrites)",
		Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
			made, err := config.Init()
			switch {
			case err != nil:
				return err
			case made:
				fmt.Println("Wrote", config.Path())
			default:
				fmt.Println("Kept your", config.Path(), "(it already exists)")
			}
			return nil
		}})
	return cmd
}

func templateCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "template", Short: "List saved prompts", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		fmt.Println("Templates in", config.TemplatesDir())
		for _, n := range config.Templates() {
			fmt.Println(" ", n)
		}
		return nil
	}}
	cmd.AddCommand(&cobra.Command{Use: "init", Short: "Write the default templates (morning-brief, weekly-review)", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			written, err := config.InstallDefaultTemplates()
			fmt.Println("written:", written)
			return err
		}})
	return cmd
}
