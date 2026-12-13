package main

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"orch/internal/config"
	"orch/internal/vault"
)

func vaultRoot() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, err
	}
	if cfg.Vault.Path == "" {
		return cfg, errors.New("vault.path is not set in " + config.Path())
	}
	return cfg, nil
}

func needWrite(cfg config.Config) error {
	if !cfg.Vault.Write {
		return errors.New("vault writes are off. Set vault.write: true in " + config.Path())
	}
	return nil
}

func vaultCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "vault", Short: "Read and change task lines in your Obsidian vault (off until vault.path is set)"}
	var due string
	add := &cobra.Command{Use: "add <text>", Short: "Add a personal task to today's Plan (needs vault.write)", Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := vaultRoot()
			if err != nil {
				return err
			}
			if err := needWrite(cfg); err != nil {
				return err
			}
			var d time.Time
			if due != "" {
				if d, err = time.ParseInLocation("2006-01-02", due, time.Local); err != nil {
					return errors.New("--due must look like 2026-12-14")
				}
			}
			return vault.AddPersonal(cfg.Vault.Path, args[0], d, time.Now())
		}}
	add.Flags().StringVar(&due, "due", "", "due date, YYYY-MM-DD")
	cmd.AddCommand(add,
		&cobra.Command{Use: "ls", Short: "List open task lines with a number", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
			cfg, err := vaultRoot()
			if err != nil {
				return err
			}
			now := time.Now()
			for i, it := range vault.Open(vault.Items(cfg.Vault.Path, now)) {
				due := "          "
				if !it.Due.IsZero() {
					due = it.Due.Format("2006-01-02")
				}
				fmt.Printf("%3d  %s  %s\n", i+1, due, it.Text)
			}
			for _, w := range vault.Warnings(cfg.Vault.Path, now) {
				fmt.Println("warn:", w)
			}
			return nil
		}},
		&cobra.Command{Use: "done <number>", Short: "Tick a task line from `orch vault ls` (needs vault.write)", Args: cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				cfg, err := vaultRoot()
				if err != nil {
					return err
				}
				if err := needWrite(cfg); err != nil {
					return err
				}
				n, err := strconv.Atoi(args[0])
				open := vault.Open(vault.Items(cfg.Vault.Path, time.Now()))
				if err != nil || n < 1 || n > len(open) {
					return fmt.Errorf("no task number %q. Run `orch vault ls`", args[0])
				}
				return vault.Tick(open[n-1], time.Now())
			}},
	)
	return cmd
}
