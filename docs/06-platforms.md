# 06 — macOS and Linux

Status: final draft, waiting for your approval. Written 2026-12-13.
Targets: macOS (Apple Silicon and Intel), Ubuntu, and Omarchy (Arch Linux).

## 1. What I verified, and what I did not

Verified on this machine (Omarchy):

- A test program that uses the exact libraries and versions of the plan builds for all four targets with no C compiler (`CGO_ENABLED=0`): `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`. `go vet` is clean.
- The test program used: Bubble Tea v2.3.0, Bubbles v2.2.2, Lip Gloss v2.1.1, Huh v2.0.3, fsnotify v1.10.1, cobra v1.10.2, yaml.v3 v3.0.1, `syscall.Flock`, `syscall.Kill(pid, 0)` and `time/tzdata`. This also confirmed the API names used in `05-tui-design.md`: `tea.RequestBackgroundColor`, `BackgroundColorMsg.IsDark`, `tea.NewView`, `tea.KeyPressMsg`, `help.DefaultStyles`, `huh.ThemeFunc(huh.ThemeBase16)`, `Text.ExternalEditor`, `WithAccessible`.
- Claude Code's background supervisor supports macOS and Linux (Anthropic's agent view docs name both).

Not verified: anything at run time on macOS or Ubuntu. I have no Mac here, and your Ubuntu machine is not this one. Milestone M0 and the CI plan (section 5) cover this.

## 2. Differences, and the rule for each

| Area | macOS | Ubuntu | Omarchy | Rule for `orch` |
|---|---|---|---|---|
| Config and data folders | `~/Library/Application Support` is the Apple way | `~/.config`, `~/.local/share` | same as Ubuntu | Use `$XDG_CONFIG_HOME` and `$XDG_DATA_HOME` if set. Otherwise `~/.config/orch` and `~/.local/share/orch`, on all systems. Never call `os.UserConfigDir` (it gives the Apple path). One set of docs and dotfiles for every machine. |
| How `claude` is found | A normal program on `PATH` | same | **A wrapper script.** `~/.local/state/omarchy/agent-accounts/bin/claude` runs `omarchy-agent-account-exec`, which sets `CLAUDE_CONFIG_DIR` for the selected account and then runs the real binary | Run `claude` by name from `PATH`. Pass the whole environment through, except `ANTHROPIC_API_KEY`. Never hard-code `~/.claude`. Find the Claude folder as `$CLAUDE_CONFIG_DIR`, else `~/.claude`. `claude_path` in `config.yaml` overrides. `orch doctor` prints the path it found. |
| One daemon only | `flock` works | works | works | `syscall.Flock` on `daemon.lock` (compiled for all four targets). |
| Watching files | fsnotify uses kqueue. It needs one file handle per watched file | inotify | inotify | Watch folders, not files. Wait 100 ms and merge events. |
| File names | The default disk is case-insensitive | case-sensitive | case-sensitive | Task files are `T12-lowercase-slug.md`. Never depend on letter case. |
| Time zones | system | system, but a minimal install may lack the database | system | Add `import _ "time/tzdata"`. Cron runs in local time. If the clock jumps forward, the next tick runs. If it repeats an hour, a task runs once (the rule uses the last start time). |
| Notifications | `osascript` (always there) | `notify-send` (needs `libnotify-bin`; desktop installs have it) | `notify-send` | One function: `notify.Send(title, body)`. On macOS, pass the text as arguments to a fixed AppleScript, never inside the script text. Task titles are your text, and this avoids injection. If no tool exists, ring the terminal bell and show a banner in the TUI. |
| Background service | LaunchAgent | `systemd --user` | `systemd --user` | `orch daemon install` writes the right file for the system (section 3). |
| Editor for long prompts | often no `$EDITOR` | often unset | usually set | Order: `editor` in config, `$VISUAL`, `$EDITOR`, then `vi`. |
| Icons and fonts | no Nerd Font by default | no Nerd Font by default | JetBrainsMono Nerd Font (checked here) | Default `icons: unicode`. `nerd` is optional. |
| Long prompts | `ARG_MAX` is about 1 MB in total | about 128 KB per argument | same | A prompt goes as one argument. `orch` refuses prompts over 100 KB and says so. |
| Shell | zsh by default | bash | zsh here | `orch` never runs a shell. It starts `claude` with an argument list. There are no quoting problems, and a prompt cannot inject a command. |
| Clipboard | `pbcopy` | `xclip` or `wl-copy` | `wl-copy` | Not used in v1. |
| Sleep | The Mac sleeps | may suspend | may suspend | Schedules do not run while the machine sleeps. The `catchup` field decides what happens after. `orch` does not keep the machine awake. |

## 3. Running the scheduler in the background

Both service managers start programs with a **very small `PATH`**. They do not read your shell profile. So they cannot find `claude`, or `node` if your `claude` needs it (yours lives under mise on this machine). On Omarchy they also miss `omarchy-agent-account-exec`.

`orch daemon install` fixes this by writing your current `PATH` and `CLAUDE_CONFIG_DIR` into the service file. Run it from your normal shell. If you change your setup, run it again. `orch doctor` shows the saved values and checks that `claude --version` works inside the service environment.

**Keep the sessions alive.** Claude's background supervisor starts on demand when `orch` runs `claude --bg`. It may end up in the service's process group. By default, systemd kills the whole group when you stop or restart a service, and launchd does the same. That would stop every running session. So the Linux unit sets `KillMode=process`, and the macOS plist sets `AbandonProcessGroup` to true. Both mean "kill only the main process". I did not test this. Check 10 of milestone M0 and a check in M3 test it.

| System | File | Start | Stop |
|---|---|---|---|
| Linux (Ubuntu, Omarchy) | `~/.config/systemd/user/orch.service` | `systemctl --user enable --now orch` | `systemctl --user disable --now orch` |
| macOS | `~/Library/LaunchAgents/dev.orch.daemon.plist` | `launchctl bootstrap gui/$(id -u) <plist>` | `launchctl bootout gui/$(id -u) <plist>` |

- On a Linux machine with no login session (a server), run `loginctl enable-linger $USER` once so the user service keeps running.
- The `launchctl` commands are from my knowledge, not tested here. Check them on a Mac in M0.

**Login on macOS.** I believe Claude Code keeps your login in the macOS Keychain, and in a file under the Claude folder on Linux. This is from memory. Check Anthropic's authentication page. If it is true, a scheduled run on a Mac needs you to be logged in with an unlocked Keychain. A locked or sleeping Mac can make a run fail with an authentication error. `orch` shows that error as it is and does not hide it. Test this in M0.

For a headless Linux box, Anthropic documents `claude setup-token` and the `CLAUDE_CODE_OAUTH_TOKEN` variable for scripts. If you choose that, you put the variable into the service file yourself. `orch` never creates, reads or stores a token, and it passes the variable through unchanged.

## 4. Terminals

`orch` needs only basic features. It uses more when the terminal has them. These notes come from general knowledge, not from tests here. The M0b checklist tests them.

| Terminal | Colors | Reply to the background-color question | Notes |
|---|---|---|---|
| Ghostty (yours) | 16 million | yes | Full features. |
| Kitty, WezTerm, iTerm2, Alacritty | 16 million | yes (check Alacritty) | Fine. |
| GNOME Terminal (Ubuntu default) | 16 million | yes | Fine. |
| macOS Terminal.app | 256 | no | Bubble Tea reduces colors by itself. `orch` falls back after 250 ms and assumes a dark theme. Use the 16-color fallback. |
| Inside tmux | depends | may fail | Same fallback. |
| VS Code terminal | 16 million | yes | Fine. |

## 5. Tests and releases for both systems

- GitHub Actions runs on `ubuntu-latest` and `macos-latest`: `go vet ./...`, `go test ./...`, and a build for the four targets with `CGO_ENABLED=0`.
- Test helper scripts use only POSIX shell. No GNU-only options such as `sed -i`, `date -d` or `readlink -f`. They behave differently on macOS.
- No test starts a real Claude turn. The fake `claude` script prints saved output on both systems.
- Release later with GoReleaser: `darwin` and `linux`, `amd64` and `arm64`. A binary downloaded by a browser on macOS gets a quarantine flag and is blocked until you clear it. `go install` and Homebrew do not have this problem. Use one of those first.

## 6. Extra items for milestone M0 (the spike)

Do these on the Mac too:

1. The same checks as on Linux (1 to 5 and 8 in `04-implementation-plan.md`, section 11).
2. Start a `launchd` agent that runs `claude --version` and `claude auth status`. Does it work with the screen locked?
3. Does `claude agents --json` show the same fields on macOS?
4. Where does your macOS Claude Code keep its login? Is the Keychain unlocked when the agent runs at 07:30?
