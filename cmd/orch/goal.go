package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"orch/internal/config"
	"orch/internal/form"
	"orch/internal/goal"
)

func goalCmd() *cobra.Command {
	var pdf, title, at, model, effort string
	var every int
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
			if err := goal.New(dir, config.ExpandHome(pdf), title, every); err != nil {
				return err
			}
			if err := r.Store.Save(&t); err != nil {
				return err
			}
			fmt.Printf("Made %s %q in %s. It runs on %q.\n", t.ID, title, config.Tilde(dir), schedule)
			fmt.Printf("Edit %s to change the rules.\n", config.Tilde(filepath.Join(dir, "GOAL.md")))
			fmt.Printf("Start now to make the plan: orch task run %s, then orch task open %s\n", t.ID, t.ID)
			return nil
		}}
	newCmd.Flags().StringVar(&pdf, "pdf", "", "the book PDF; it is copied into the folder as book.pdf")
	newCmd.Flags().StringVar(&title, "title", "", "task title (default: the folder name)")
	newCmd.Flags().IntVar(&every, "every", 1, "days between sessions: 1 = daily, 7 = weekly")
	newCmd.Flags().StringVar(&at, "at", "08:00", "time of the session, hh:mm")
	newCmd.Flags().StringVar(&model, "model", "", "Claude model (default: Claude Code's own)")
	newCmd.Flags().StringVar(&effort, "effort", "", "effort level (default: Claude Code's own)")
	cmd := &cobra.Command{Use: "goal", Short: "Book goals: read a part, take a quiz, move on when you pass"}
	cmd.AddCommand(newCmd)
	return cmd
}
