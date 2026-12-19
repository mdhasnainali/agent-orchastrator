package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"orch/internal/config"
	"orch/internal/discord"
)

func discordCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "discord", Short: "The Discord bot that posts task news (off until discord.token_file is set)"}
	cmd.AddCommand(&cobra.Command{Use: "test", Short: "Send one message to each channel in config.yaml", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			r, err := load()
			if err != nil {
				return err
			}
			bot, err := discord.Open(r.Cfg.Discord)
			if err != nil {
				return err
			}
			if bot == nil {
				return errors.New("discord.token_file is not set in " + config.Path())
			}
			if st, err := os.Stat(r.Cfg.Discord.TokenFile); err == nil && st.Mode().Perm()&0o077 != 0 {
				fmt.Printf("warn: other users can read %s. Run: chmod 600 %s\n", r.Cfg.Discord.TokenFile, r.Cfg.Discord.TokenFile)
			}
			channels := map[string]string{} // channel id -> who uses it
			if c := r.Cfg.Discord.DefaultChannel; c != "" {
				channels[c] = "default_channel"
			}
			for name, p := range r.Cfg.Projects {
				if p.DiscordChannel != "" {
					channels[p.DiscordChannel] = "project " + name
				}
			}
			if len(channels) == 0 {
				return errors.New("no channel: set discord.default_channel or a project's discord_channel")
			}
			failed := false
			for id, who := range channels {
				if _, err := bot.Send(id, "orch is connected. Task threads for "+who+" go here."); err != nil {
					fmt.Printf("FAIL  %s (%s): %v\n", id, who, err)
					failed = true
					continue
				}
				fmt.Printf("ok    %s (%s)\n", id, who)
			}
			if failed {
				return errors.New("check the channel id, and that the bot is in the server with the permissions in docs/08-goals-and-discord.md")
			}
			fmt.Println("Restart the scheduler so it uses Discord: orch daemon status shows how.")
			return nil
		}})
	return cmd
}
