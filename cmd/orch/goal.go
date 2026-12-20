package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/goal"
	"orch/internal/runner"
	"orch/internal/task"
)

func goalCmd() *cobra.Command {
	var pdf, title, at, model, effort string
	var every int
	var notes string
	newCmd := &cobra.Command{Use: "new <folder>", Short: "Make a book goal: a folder with the PDF and a task that teaches and quizzes you",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			r, err := load()
			if err != nil {
				return err
			}
			dir, err := filepath.Abs(config.ExpandHome(args[0]))
			if err != nil {
				return err
			}
			tasks, _, err := r.Store.List()
			if err != nil {
				return err
			}
			if old, ok := goal.Of(tasks, dir); ok {
				return fmt.Errorf("%s · %s already uses %s. Change its rules in GOAL.md, or delete it first: orch task rm %s", old.ID, old.Title, config.Tilde(dir), old.ID)
			}
			if title == "" {
				title = filepath.Base(dir)
			}
			schedule, err := goal.Schedule(every, at, time.Now())
			if err != nil {
				return err
			}
			t := goal.Task(dir, title, schedule)
			t.Model, t.Effort = model, effort
			if _, err := form.Validate(r.Cfg, t); err != nil {
				return err
			}
			if err := goal.New(dir, config.ExpandHome(pdf), title, every, notes); err != nil {
				return err
			}
			if err := r.Store.Save(&t); err != nil {
				return err
			}
			fmt.Printf("Made %s %q in %s. It runs on %q.\n", t.ID, title, config.Tilde(dir), schedule)
			fmt.Printf("Edit %s to change the rules.\n", config.Tilde(filepath.Join(dir, "GOAL.md")))
			if goal.Read(dir).Planned {
				return nil
			}
			p := goal.PlanTask(dir, title, t.ID)
			p.Model, p.Effort = model, effort
			if err := r.Store.Save(&p); err != nil {
				return err
			}
			fmt.Printf("Made the plan task %s. Start it, then answer it until you approve the plan: orch run %s, then orch open %s\n", p.ID, p.ID, p.ID)
			return nil
		}}
	newCmd.Flags().StringVar(&pdf, "pdf", "", "the book PDF; it is copied into the folder as book.pdf")
	newCmd.Flags().StringVar(&title, "title", "", "task title (default: the folder name)")
	newCmd.Flags().IntVar(&every, "every", 1, "days between sessions: 1 = daily, 7 = weekly")
	newCmd.Flags().StringVar(&at, "at", "08:00", "time of the session, hh:mm")
	newCmd.Flags().StringVar(&model, "model", "", "Claude model (default: Claude Code's own)")
	newCmd.Flags().StringVar(&effort, "effort", "", "effort level (default: Claude Code's own)")
	newCmd.Flags().StringVar(&notes, "notes", "", "instructions for the tutor and the plan, like \"skip chapter 1, focus on replication\"; saved in GOAL.md")
	cmd := &cobra.Command{Use: "goal", Short: "Book goals: read a part, take a quiz, move on when you pass (also the Goals tab, key 5)"}
	cmd.AddCommand(newCmd,
		&cobra.Command{Use: "ls", Short: "List goals with their progress", Args: cobra.NoArgs, RunE: listGoals},
		&cobra.Command{Use: "pause <id>", Short: "Stop the scheduled sessions of a goal", Args: cobra.ExactArgs(1),
			RunE: withTask(func(r runner.Runner, t task.Task, _ []string) error { return setGoalOn(r, t, false) })},
		&cobra.Command{Use: "resume <id>", Short: "Start the scheduled sessions of a goal again", Args: cobra.ExactArgs(1),
			RunE: withTask(func(r runner.Runner, t task.Task, _ []string) error { return setGoalOn(r, t, true) })},
	)
	return cmd
}

func listGoals(*cobra.Command, []string) error {
	r, err := load()
	if err != nil {
		return err
	}
	tasks, _, err := r.Store.List()
	if err != nil {
		return err
	}
	w := table()
	fmt.Fprintln(w, "ID\tTITLE\tPROGRESS\tSTATE\tLAST SCORE\tSESSIONS\tFOLDER")
	n := 0
	for _, t := range tasks {
		if t.Kind != "goal" {
			continue
		}
		n++
		st := goal.Read(config.ExpandHome(t.Dir))
		progress, score, sessions := "-", "-", goal.Describe(t.Schedule)
		if len(st.Parts) > 0 {
			progress = fmt.Sprintf("%d/%d", st.Passed, len(st.Parts))
		}
		if st.Score != "" {
			score = strings.TrimSuffix(st.Score, "%") + "%"
		}
		if !t.Enabled {
			sessions = "paused"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Title, progress, st.Word(), score, sessions, t.Dir)
	}
	if n == 0 {
		fmt.Println("No goals yet. Make one with: orch goal new <folder> --pdf <book.pdf>, or press n on the Goals tab of orch.")
		return nil
	}
	return w.Flush()
}

func setGoalOn(r runner.Runner, t task.Task, on bool) error {
	if t.Kind != "goal" {
		return fmt.Errorf("%s is not a goal", t.ID)
	}
	t.Enabled = on
	if err := r.Store.Save(&t); err != nil {
		return err
	}
	fmt.Printf("%s %s · %s\n", map[bool]string{true: "Resumed", false: "Paused"}[on], t.ID, t.Title)
	return nil
}
