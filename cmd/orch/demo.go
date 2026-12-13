package main

import (
	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"orch/internal/tui"
)

func demoCmd() *cobra.Command {
	var empty bool
	var dump string
	c := &cobra.Command{Use: "demo", Hidden: true, Short: "Screens with fake data", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if dump != "" {
				return tui.Dump(dump)
			}
			_, err := tea.NewProgram(tui.New(empty)).Run()
			return err
		}}
	c.Flags().BoolVar(&empty, "empty", false, "show the empty state")
	c.Flags().StringVar(&dump, "dump", "", "write every screen as text files to this folder, then exit")
	return c
}
