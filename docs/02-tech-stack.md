# 02 — Tech stack

Status: decided (Go + Bubble Tea). Written 2026-12-13.
Versions were read from the Go module proxy on 2026-12-13. Your machine has Go 1.27.4.

## 1. Decision

Go. Bubble Tea v2 for the TUI. Huh v2 for the prompt form. Plain files for storage. No database. Runs on macOS and Linux (Ubuntu, Omarchy). Verified: it builds for `linux/amd64`, `linux/arm64`, `darwin/arm64` and `darwin/amd64` with no C compiler. See `06-platforms.md`.

## 2. Why Go

The tool mostly waits: for a child process, for a timer, for you. It does little computing. The best language is the one where "watch some child processes and a clock" is short and hard to get wrong.

1. **Process supervision is short.** `os/exec`, goroutines and `context` for cancel. No async syntax.
2. **Proven for this job.** Claude Squad manages many Claude Code sessions with tmux and git worktrees. It is written in Go.
3. **One file to install.** `go build` makes one binary. No C compiler. It runs as a background service (systemd or launchd) with nothing else.
4. **Fast loop.** Go builds in seconds. You see your first screen early.
5. **The TUI fits.** Bubble Tea has `tea.ExecProcess`. It pauses the TUI, gives your terminal to another program, and comes back when that program exits. That is exactly what `claude attach` needs.

## 3. When Rust would be better

- You want to draw a live Claude terminal inside your own screen. That needs a terminal emulator. Rust has better parts for it. `orch` avoids it on purpose. Claude shows its own chat.
- You want to learn Rust. Then accept a slower start.

Speed and memory do not matter here.

If you ever choose Rust: `ratatui` 0.31, `crossterm`, `tokio`, `clap`, `serde_yaml`-style YAML crate, `notify`. I did not check versions except ratatui.

Python with Textual is the fastest way to a first screen. It loses on shipping one binary and on supervising processes. TypeScript with Ink needs Node at run time.

## 4. Libraries

| Need | Library | Version | Notes |
|---|---|---|---|
| TUI framework | `charm.land/bubbletea/v2` | v2.3.0 | Both `charm.land/...` and `github.com/charmbracelet/bubbletea/v2` resolve today. Use `charm.land`. |
| List, text input, viewport, help | `charm.land/bubbles/v2` | v2.2.2 | |
| Styling | `charm.land/lipgloss/v2` | v2.1.1 | |
| Forms (the prompt form) | `charm.land/huh/v2` | v2.0.3 | `Text` field (multi-line) with `ExternalEditor(true)`: `ctrl+e` opens `$EDITOR`. `Select` field for model, effort and so on. A form is a normal Bubble Tea model, so it embeds in the TUI. It also runs standalone. |
| CLI commands | `github.com/spf13/cobra` | v1.10.2 | |
| YAML (frontmatter and config) | `gopkg.in/yaml.v3` | v3.0.1 | One format for everything. |
| Cron expressions | `github.com/adhocore/gronx` | v1.20.17 | Parse cron, find previous and next run. Check the exact functions in M3. |
| Watch the tasks folder | `github.com/fsnotify/fsnotify` | v1.10.1 | |
| Everything else | Go standard library | | `os/exec`, `encoding/json`, `log/slog`, `embed`, `syscall` (file lock), `time/tzdata`, `testing`. |
| Remove color codes from `claude logs` | `github.com/charmbracelet/x/ansi` | v0.12.0 | Already pulled in by Bubble Tea. Use `ansi.Strip`. |
| Omarchy theme file | A 15-line parser, no library | | Reads `key = "value"` lines of `colors.toml`. See `05-tui-design.md`, section 3. |

Warning about Bubble Tea and Huh: the API changed between v1, the v2 betas and the final v2. Old blog posts and many AI answers show v1 code. Read the current v2 docs when you write code. Context7 can fetch them.

## 5. What we do not use, and why

| Skipped | Reason |
|---|---|
| SQLite or any database | You do not want chat stored. Tasks are a few text files. |
| An ORM | No database. |
| A PTY library | We never host a terminal. `claude --bg` and `claude attach` do it. |
| A tmux library | Only a possible fallback later. Shell out if needed. |
| The Claude Agent SDK | Anthropic says to use an API key with it. See `01-architecture.md`, section 4. |
| A socket between TUI and daemon | They share the tasks folder and ask `claude agents --json`. |
| `robfig/cron` | Latest tag is old (v3.0.1). We only need "parse and find next time". |
| A web framework | No web UI. |

## 6. Project layout

```
agent-orchastrator/
├── cmd/orch/main.go          # starts cobra
├── internal/
│   ├── config/               # config.yaml
│   ├── task/                 # task file read/write, runs.jsonl, id assignment
│   ├── claudecli/            # the ONLY package that runs `claude`; builds argv; parses agents --json
│   ├── runner/               # start a task, open a task, stop a task
│   ├── sched/                # due-run rule (M3), daemon loop, lock file
│   ├── vault/                # M4
│   ├── notify/               # notify-send on Linux, osascript on macOS, bell as fallback
│   └── tui/                  # theme/, keys/, ui/, screens/ (see 05-tui-design.md, section 11)
├── docs/
└── testdata/                 # saved real `claude agents --json` output, fake claude script
```

## 7. Testing

- A fake `claude` script prints saved output. Runner tests use it. No quota is used.
- Save a real `claude agents --json` output from your machine in `testdata/`. Parser tests read it.
- Table tests for the command builder: task in, exact `argv` out.
- Round-trip tests for the task file: read, write, read again, same result.
- `orch doctor` is the contract test against the real binary. It runs only free commands.
- Rule: no automated test ever starts a real Claude turn. It costs subscription quota.

## 8. Install and run

- Install: `go install ./cmd/orch`, or copy the binary to `~/.local/bin`.
- Daemon (M3): `orch daemon install` writes a systemd user unit on Linux and a LaunchAgent on macOS. See `06-platforms.md`, section 3.
- Notifications: `notify-send` on Linux, `osascript` on macOS.
- Files: see `04-implementation-plan.md`, section 3.
