# 07 — User manual

This manual covers what works today: milestone M1 (commands) and M0b (the look prototype, `orch demo`). The real full-screen app (M2) is partly built (see section 9b). The scheduler (M3) is not built yet. When they are, this file grows.

`orch` is a task manager for Claude Code. You save a task: a prompt, a model, an effort level. You run it. `orch` starts a Claude Code background session. You can list, read, attach to and stop every session of the task.

`orch` keeps only the task and a list of session ids. Claude keeps the chat. `orch` uses your own `claude` login. It needs no API key.

## 1. Install

You need Go and the `claude` program. Run these in the project folder:

```
go build -o ~/.local/bin/orch ./cmd/orch
orch doctor
```

`orch doctor` checks your setup. It prints `ok`, `warn` or `FAIL` for each item. Fix every `FAIL` first.

## 2. First setup

Create `~/.config/orch/config.yaml`. The only required part is one project:

```yaml
projects:
  myapp:
    path: ~/code/myapp
    model: sonnet        # default for new tasks in this project
    effort: high
    permission: acceptEdits
```

A project is a name for a folder. Claude runs inside that folder.

Open `claude` once in each project folder and accept the trust question. Without this, `claude --bg` stops with `Workspace not trusted`.

Other settings you may change (all are optional):

| Setting | Default | Meaning |
|---|---|---|
| `tasks_dir` | `~/.local/share/orch/tasks` | Where task files live. It can be a folder in your Obsidian vault. |
| `max_live_sessions` | 3 | `orch run` refuses to start when this many sessions are working or blocked. |
| `models` | `fable`, `opus`, `sonnet`, `haiku`, `claude-fable-5-2`, `claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5` | Models in the form. An alias (`opus`) always means the newest model of that family. A full name (`claude-opus-4-8`) is one fixed version. Add older versions here as full names. "Other…" is always there. |
| `allow_bypass_permissions` | false | Shows `bypassPermissions` in the form. |
| `claude_path` | empty | Full path to `claude`. Empty means find it on `PATH`. |

If `XDG_CONFIG_HOME` or `XDG_DATA_HOME` is set, `orch` uses it.

## 3. Your first task

Run:

```
orch task new
```

The form opens inside the app, on one page. Fields that do not apply are hidden until you need them.

- **Start from.** (New tasks, when you have templates.) Pick a saved prompt, or Blank.
- **Title** and **Prompt.** Press `ctrl+e` to write the prompt in your editor. Press `ctrl+o` to ask Claude to improve it (uses a little quota). Press `ctrl+o` again to get your own text back.
- **Project, Model, Effort, Permission, Allowed tools, Git worktree.** Pick with `←` `→`. When you change the project, the model, effort and permission you did not touch move to that project's settings.
- **When.** Save only, Run now, Once, or Repeat. Once asks for a date and time. Repeat asks for every day, weekdays, every week (with the day) or your own cron line, then the time. "If missed" says what to do with a run that was missed because the machine was off.

On a wide window (120 columns or more) a Summary panel shows the task in plain words, the next run time, and the exact `claude` command. Move between fields with `tab` and `shift+tab` (or `↑` `↓`). Go to `[ Save ]` and press `enter`. Press `esc` or `ctrl+c` to cancel. If you changed something, `esc` asks first: press `esc` again to discard.

If Save finds a problem, the cursor jumps to the field to fix and the bottom line says what is wrong.

Choices use Claude's own words:

- **Model and Version.** Model is the family: Fable, Opus, Sonnet or Haiku. Version lists "latest" and each fixed version from the `models` setting, for example `5.5` and `4.8`. "latest" passes the alias (`--model opus`): Claude Code picks the newest Opus, so it changes when a new version comes out. A fixed version passes the full name (`--model claude-opus-5-5`), so a task you repeat always uses the same model. The line under the field shows exactly what is passed. "Default" passes nothing, so Claude Code uses its own setting.
- **Effort.** `low`, `medium`, `high`, `xhigh`, `max`. Higher thinks longer, is slower and uses more of your limit. "Default" passes nothing.
- **Permission.** Default passes no `--permission-mode`, so Claude Code uses the mode and the allowed tools from its own settings. The Allowed tools rows are hidden while Default is chosen. The other values are the `--permission-mode` values. `manual`: Claude asks before it edits a file or runs a command. `acceptEdits`: edits are allowed, other actions still ask. `auto`: Claude's auto mode decides. `dontAsk`: Claude never asks, and an action that needs approval is refused, so tick the tools it may use. `plan`: Claude only makes a plan. `bypassPermissions` (only if `allow_bypass_permissions` is true): no checks at all.
- **Allowed tools.** (Shown when Permission is not Default.) Tick the tools that Claude may use without asking. These are the names for `claude --allowedTools`: `Read`, `Grep`, `Glob`, `Edit`, `Write`, `Bash(git *)` and `WebFetch`. Move with `←` `→` and tick with `space`. A new task starts with `Read`, `Grep` and `Glob`. "More tools" takes any other name or pattern, for example `Bash(npm test)`, separated by commas.
- **Git worktree.** Yes: Claude makes a git worktree for the task, a separate copy of the project on its own branch. Your files stay untouched. When the session is done, you review the branch and merge it yourself; `orch` does not merge for you. No: Claude works in the project folder itself and may change your files.

Two checks stop a bad save:

- `dontAsk` with no allowed tools is refused. Claude could do nothing.
- A bad cron line is refused.

## 4. Run a task and look at it

```
orch run T1               # start a background session now
orch sessions T1          # list every session of the task, with its state
orch logs T1              # recent output of the latest session
orch logs T1 2            # recent output of run 2
orch open T1              # attach to the latest session
orch open T1 2            # attach to run 2
orch stop T1              # stop the latest session
```

Each `orch run` makes a new session. Run the task three times and `orch sessions T1` shows three rows.

States you will see: `working`, `blocked` (waiting for you), `done`, `failed`, `stopped`, and `chat only`. `chat only` means Claude no longer lists the session. `orch open` then runs `claude --resume` and shows the old chat. If Claude already deleted it, Claude says so.

`orch open` hands your terminal to `claude`. When `claude` exits, `orch` exits. Check Claude's help for how to detach.

## 5. Other commands

| Command | What it does |
|---|---|
| `orch task ls` | All tasks, with the number of sessions. A broken file shows as an `ERROR` row. |
| `orch task edit T1` | Open the form for an existing task. |
| `orch ls` | Every Claude session on this machine, with the task that started it. A `-` means you started it by hand. |
| `orch doctor` | Check `claude`, login, config, projects and the 30-day chat cleanup. |

## 6. The files

A task is one Markdown file, for example `~/.local/share/orch/tasks/t1-fix-flaky-test.md`. The settings are at the top. The prompt is the body. You can edit it by hand in any editor. The format is in `04-implementation-plan.md`, section 4.

Next to it is `T1.runs.jsonl`. One line per run. It holds ids only, never chat text. Do not edit it. `orch` uses it to find the sessions of a task.

`orch` rewrites a task file when you save the form. It can drop comments you wrote in the settings part.

## 7. Safety rules

- `orch` removes `ANTHROPIC_API_KEY` from every `claude` it starts. Your subscription is used, not your API account.
- `orch` never reads your login token.
- `orch` never runs a shell. A prompt cannot run a command.
- A prompt over 100 KB is refused.
- Do not use `orch` to run many agents in parallel. Anthropic's limits assume ordinary personal use.

## 8. Problems

| Message | What to do |
|---|---|
| `Workspace not trusted` | Run `claude` once in that project folder. Accept the question. |
| `project "x" is not in config.yaml` | Add the project to `config.yaml`, or edit the task. |
| `N sessions are already working or blocked` | Wait, or stop one with `orch stop`. Or raise `max_live_sessions`. |
| `the base session is still working` | The task has `start: resume`. Use `fork` or wait. |
| `session started, but it is not in claude agents --json` | The session exists but `orch` could not find it. Run `orch ls` to check. The `claude` output may have changed. |
| `no task "T9"` | Check `orch task ls`. |

## 9a. The look prototype: `orch demo`

`orch demo` opens the full-screen app with **fake data**. Nothing in it is real and it never runs `claude`. Use it to judge the look and tell me what to change.

```
orch demo            # the screens with fake tasks
orch demo --empty    # the empty state
NO_COLOR=1 orch demo
ORCH_ICONS=ascii orch demo
```

Keys:

| Key | Action |
|---|---|
| `1` to `4`, `[` `]` | Switch tab: Home, Tasks, Calendar, Learn |
| `↑ ↓` or `j k` | Move |
| `w` | Watch: full-screen live output. `f` follow, `esc` back |
| `x` | Stop a session. A popup asks first. The default is No |
| `n` | New task form |
| `tab` | Tasks: move between the task list and its sessions |
| `→` or `l` | Tasks, narrow window: open the sessions page |
| `s` | Tasks: cycle scope (All, Scheduled, Active, Done) |
| `/` | Filter. `esc` clears it |
| `?` | All keys |
| `ctrl+p` | Command palette. Type to filter |
| `b` | Demo only: show the scheduler banner, then the error banner |
| `q` | Quit |

The colors come from your Omarchy theme (`~/.local/state/omarchy/current/theme/colors.toml`). Switch the theme and the demo changes within a second. Without Omarchy it uses your terminal's 16 colors. With `NO_COLOR` set it uses no color.

The window must be at least 60×16. Below 100 columns you get one pane.

Review list: see `05-tui-design.md`, section 13.

## 9b. The real app: `orch`

Run `orch` with no arguments. It opens the same screens as the demo, with your real tasks and sessions. It reads `claude agents --json` every 2 seconds (5 seconds over SSH).

- **Home.** Needs you, Running, Upcoming (the next 8 scheduled runs, computed from your cron lines) and Recent (last 24 hours). Sessions that orch did not start are not shown. The right pane shows live output from `claude logs`.
- **Tasks.** All tasks, with all sessions of the selected task.

Keys that act on real data:

| Key | Action |
|---|---|
| `enter` | Attach to the session. When you leave, you are back in `orch`. On an Upcoming row it opens the task. A session Claude no longer lists opens with `claude --resume`. |
| `r` | Run the task now |
| `f` | Tasks: run again as a fork of the selected session |
| `x` | Stop the session (asks first) |
| `n` / `e` | New task / edit task. The form opens in the app. |
| `d` | Tasks: mark the task done, or not done |
| `w` | Watch the live output full screen |

`orch` sends a desktop notification when a session of one of your tasks becomes `blocked`, `done` or `failed`. The first read after you start sends nothing.

On the Tasks tab, a task that has sessions working or waiting for you shows how many, for example `2 live`. Edits to task files show up at once (a file watcher).

## 9c. The scheduler

A task with a `schedule` (cron line) or `at` (one time) starts by itself while the daemon runs.

```
orch daemon              # run in the foreground (ctrl+c stops it)
orch daemon install      # write the service file, with your PATH saved in it
orch daemon status
orch daemon uninstall
```

`orch daemon install` writes `~/.config/systemd/user/orch.service` on Linux, or a LaunchAgent on macOS. It prints the command that starts it. The file makes systemd or launchd kill only the main process, so a restart does not stop your Claude sessions.

Rules:

- The daemon wakes every 30 seconds. Only one daemon can run (a lock file).
- A run is due when the latest cron tick is newer than the last line of the runs file. `catchup: skip` allows 2 minutes of delay. `catchup: run_once` allows 24 hours.
- At most `max_live_sessions` sessions work at the same time. A due task waits.
- A task with `start: resume` is skipped while its base session is working. The skip is written to the runs file.
- Two failed scheduled runs in a row turn the schedule off and send a notification. Turn it on again in the form.
- Each day, finished scheduled sessions older than `cleanup_scheduled_after_days` are removed from Claude's list with `claude rm`. The chat stays.
- When the daemon runs, it sends the notifications. The app sends none.

`orch doctor` shows the scheduler state and checks that `claude` works with the PATH saved in the service file.

## 9d. Templates and prompt improvement

`orch template init` writes two starter prompts (`morning-brief`, `weekly-review`) into `~/.config/orch/templates/`. Any `*.md` file there is a template. The first field of the form, "Start from", lists them.

In the form, `ctrl+o` sends your draft to `claude -p` (uses a little quota) and puts the result in the prompt box. Press `ctrl+o` again to get your own text back.

## 9e. Calendar, Learn and the vault (optional)

Set `vault.path` in `config.yaml` to turn this on. Without it, nothing reads any vault.

```yaml
vault:
  path: ~/path/to/your/vault
  write: false      # writes are off until you set true
```

- **Calendar** tab: two views. Press `v` to switch.
  - **Month.** A grid of the month. Each day is a tile. The more items a day has, the stronger the tile color. Under the number you see the counts: `◆` planned runs, `○` vault tasks (red when overdue), `✓` runs that finished, `✗` runs that failed. On a tall window each tile also lists its first items. The selected day is framed, and its full list is in the Day panel (wide window) or under the grid (narrow window).
  - **List.** Days in order, each with its items, time and "in 11h". `enter` on an item opens its task.
  - Keys: `←` `↑` `↓` `→` move by day or week, `,` and `.` (or `pgup` `pgdn`) change month, `t` goes to today, `enter` in the month view opens the list at that day, and `n` starts a new task for the selected day.
  - Planned runs come from your cron lines. Finished runs come from your sessions. Dated tasks come from the vault, if you turned it on.
- **Learn** tab: notes in `00 Home/08 Life Planning/Tracks/` with a `track:` and a `next:` field. `enter` starts a session in the vault folder. The first prompt is the `next` text. The task file is saved in orch's own folder, not in the vault.
- `orch vault ls` lists open task lines and shows soft warnings (more than 3 items today, more than 2 active tracks).
- `orch vault add "text" --due 2026-12-20` adds one line under `## 🎯 Plan` in today's note. `orch vault done 3` ticks line 3 of `orch vault ls`. Both need `vault.write: true` and change one line only.

The folder names above come from the plan in `03-workflows.md`. Change them in `internal/vault/vault.go` if yours differ.

## 9f. Try it with demo tasks

`examples/run.sh` runs `orch` with a demo config and three demo tasks. It touches nothing outside this folder.

```
examples/run.sh task ls
examples/run.sh              # the app
examples/run.sh run T1       # starts one tiny haiku session (uses a little quota)
```

## 9. Not built yet

- A one-click morning brief on a schedule: create a task from the `morning-brief` template and give it a schedule.
- `.ics` export, hooks, agent-to-agent messaging (M5).

## 10. Check it yourself (first real run)

I could not run a real Claude session here, because a test must not use your quota. Do this once:

1. `orch doctor`
2. `orch task new`, with a tiny prompt such as "say hi and stop", model `haiku`, effort `low`, choose "Run now".
3. `orch sessions T1`, then `orch logs T1`, then `orch open T1`.

The plan lists open questions about `claude --bg` in `04-implementation-plan.md`, section 11 (M0). If a step fails, send me the error text.
