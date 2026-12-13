package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/spf13/cobra"
	_ "time/tzdata"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/runner"
	"orch/internal/task"
	"orch/internal/tui"
)

func main() {
	if err := root().Execute(); err != nil {
		if !errors.Is(err, huh.ErrUserAborted) {
			fmt.Fprintln(os.Stderr, "error:", err)
		}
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
	cmd := &cobra.Command{Use: "orch", Short: "Task manager for Claude Code background sessions", SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return openTUI() }}
	taskCmd := &cobra.Command{Use: "task", Short: "Create, edit and list tasks"}
	taskCmd.AddCommand(
		&cobra.Command{Use: "new", Short: "Open the form for a new task", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
			return edit(task.Task{})
		}},
		&cobra.Command{Use: "edit <id>", Short: "Edit a task in the form", Args: cobra.ExactArgs(1),
			RunE: withTask(func(_ runner.Runner, t task.Task, _ []string) error { return edit(t) })},
		&cobra.Command{Use: "ls", Short: "List tasks", Args: cobra.NoArgs, RunE: listTasks},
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
		vaultCmd(),
		templateCmd(),
		&cobra.Command{Use: "doctor", Short: "Check the setup", Args: cobra.NoArgs, RunE: doctor},
	)
	return cmd
}

func edit(t task.Task) error {
	r, err := load()
	if err != nil {
		return err
	}
	res, err := form.Run(r.Cfg, t)
	if err != nil {
		return err
	}
	if err := r.Store.Save(&res.Task); err != nil {
		return err
	}
	fmt.Println("saved", res.Task.Path)
	if res.RunNow {
		return runNow(r, res.Task)
	}
	return nil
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

func openTUI() error {
	r, err := load()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	p := tea.NewProgram(tui.NewLive(tui.Live{R: r, Self: self}))
	if stop, err := tui.WatchDir(r.Cfg.TasksDir, p.Send); err == nil { // reload at once when a task file changes
		defer stop()
	}
	_, err = p.Run()
	return err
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
