# 04 — Implementation plan (v1, final draft)

Status: ready for your approval. Written 2026-12-13.

How to use it: when you approve, tell me "Implement M0b from docs/04-implementation-plan.md". I build one milestone per request, run the checks, and stop. Then you try it, and we continue.

## 1. Decisions that are fixed

- Language: Go 1.27. TUI: Bubble Tea v2, Bubbles v2, Lip Gloss v2. Forms: our own screen on the Bubbles text area. CLI: cobra. YAML: yaml.v3. Watcher: fsnotify. Cron: gronx.
- No database. Tasks are Markdown files. Chat stays inside Claude Code.
- Every task runs as a Claude Code background session (`claude --bg`). See `01-architecture.md`, section 3.
- `orch` runs the real `claude` program with your login. No API key, no Agent SDK. Rules are in `01-architecture.md`, section 5.
- Personal use. macOS and Linux (Ubuntu, Omarchy). Rules are in `06-platforms.md`. The look is in `05-tui-design.md`.
- Vault writes are off by default.

## 2. What is stored where

See `01-architecture.md`, section 2. Short version: `orch` keeps the task and a list of session ids. Claude keeps the chat and the live state.

## 3. Files on disk

```
~/.config/orch/config.yaml                 settings and project list
~/.config/orch/templates/*.md              saved prompts (same format as a task body)
~/.local/share/orch/tasks/T12-fix-flaky-test.md       one task
~/.local/share/orch/tasks/T12.runs.jsonl              every session this task started
~/.local/share/orch/daemon.lock            daemon lock (M3)
```

Folders follow `$XDG_CONFIG_HOME` and `$XDG_DATA_HOME` if set, on all systems. `tasks_dir` can point inside your vault, and Obsidian will show the tasks.

**config.yaml**

```yaml
tasks_dir: ~/.local/share/orch/tasks
max_live_sessions: 3                   # sessions that are working or blocked
cleanup_scheduled_after_days: 7        # claude rm for old finished scheduled sessions; 0 = never
allow_bypass_permissions: false        # shows "bypassPermissions" in the form only if true
optimizer_model: sonnet                # used by "optimize prompt"
claude_path: ""                        # empty = find `claude` on PATH
editor: ""                             # empty = $VISUAL, then $EDITOR, then vi
theme: auto                            # auto | omarchy | terminal | none
icons: unicode                         # unicode | ascii
reduce_motion: false
models: [fable, opus, sonnet, haiku]   # choices in the form; "custom…" is always added
projects:
  previa-api:
    path: ~/Vivasoft/PREVIA/job-fit-score/develop
    model: sonnet                      # defaults for new tasks in this project
    effort: high
    permission: acceptEdits
  vault:
    path: ~/Documents/Second_Brain_Wiki
vault:
  path: ~/Documents/Second_Brain_Wiki  # M4
  write: false
```

## 4. The task file

A Markdown file. The frontmatter holds the settings. The body is the prompt.

```markdown
---
id: T12
title: Fix flaky test
kind: code                  # code | personal | learn
status: todo                # todo | review | done; orch sets review when a run starts
project: previa-api         # key in config.yaml; gives the working directory
repos: [be, fe]             # a project with more repos: one session each
lead: fe                    # the repo whose session gets the prompt; empty = the first repo
model: sonnet               # empty = Claude's default
effort: high                # low | medium | high | xhigh | max; empty = default
permission: acceptEdits     # manual | acceptEdits | auto | dontAsk | plan
allowed_tools: []           # for example ["Read", "Grep", "Bash(git *)"]
add_dirs: []
isolate: true               # git worktree for each session
start: new                  # new | resume | fork
base_session: ""            # session id used by resume and fork
schedule: ""                # cron, for example "30 7 * * 1-5"; empty = manual
at: ""                      # one-time run, for example 2026-12-14T09:00
catchup: skip               # skip | run_once
enabled: true
created: 2026-12-13
---
The test `test_retry_backoff` fails about one run in ten.
Find the cause. Fix it. Run the test 20 times to prove it.
Do not change other tests.
```

Rules:

- The id is `T` plus the highest existing number plus one. `orch` finds it by reading the folder.
- The file name is `<id>-<slug>.md`, all lowercase after the id.
- `orch` rewrites the file only when you save the form, change `status`, or the daemon turns a schedule off. A rewrite can drop comments in the frontmatter.
- An unknown key is kept when possible. A bad value shows as an error row and does not crash anything.
- `kind: personal` and `kind: learn` may have a `vault_ref` field (M4).

## 5. The runs file: all sessions of a task

`T12.runs.jsonl` is append-only. One JSON object per line. It holds ids, never chat text. Every line is one run of the task. A tweak run is the one exception: its lines also have `prompt`, the text you typed.

```json
{"at":"2026-12-13T14:32:02+06:00","run":3,"trigger":"manual","session_id":"60edf752-63f3-4084-ba2d-c76365d92bfe","short_id":"60edf752"}
{"at":"2026-12-14T07:30:01+06:00","run":4,"trigger":"schedule","session_id":"3b1c...","short_id":"3b1c9a10"}
{"at":"2026-12-15T07:30:01+06:00","trigger":"schedule","skipped":"session busy"}
{"at":"2026-12-15T09:10:44+06:00","run":5,"trigger":"manual","session_id":"a65f1cf0-...","short_id":"a65f1cf0"}
```

- `trigger` is `manual`, `schedule`, `continue` or `new`. The last two are tweak runs, one line per session you picked; all lines of one tweak share the run number. A `continue` line has the same `session_id` as the line it continues.
- `prompt` is only on tweak runs. The prompt versions of a task are the task prompt (v1), then one per tweak run in file order. They live here, not in Claude's session files, because Claude deletes old session files.
- A `continue` line keeps the name of the session it resumes. A `new` line gets `<name>-r<run>`, from the name of the session it came from. The `dir` is always that session's folder, so a new session works in the same worktree.
- `run` counts the runs of this task. The session name is `<id>-<slug>-r<run>`, for example `T12-fix-flaky-test-r3`.
- A skipped scheduled run has `skipped` and no session. It still counts as handled, so the daemon does not try again.
- **Task status.** The task file stores `todo`, `review` or `done`. The runner writes `review` when it starts a run of a task that does not repeat, so a finished run waits for you in Review. It reads the file again before it writes, so an edit made in between is kept. `d` and `t` in the TUI write `done` and `todo`. "Working" is never stored: it comes from the live sessions, so it cannot go stale. Tasks with a cron schedule keep their status and stay off the Home board.
- The state of each session is not stored. `orch` joins `session_id` with `claude agents --json --all`. A session that Claude no longer lists is shown as "Chat only". `enter` then runs `claude --resume`.

## 6. The prompt form

The form is one page inside the TUI with a summary and a command preview (see `05-tui-design.md`, section 9). `orch task new` opens the app on the form and exits when you are done. The fields below are the same; the pages became sections of one page.

**Page 1 — Prompt**

| Field | Widget | Notes |
|---|---|---|
| Title | One-line input | Required. Used for the file name and the session name. |
| Prompt | Multi-line text | Required. `ctrl+e` opens your editor for long prompts. |
| Template | Select | Optional (M3). Fills the prompt from `templates/*.md`. |

**Page 2 — How to run**

| Field | Widget | Choices | Default |
|---|---|---|---|
| Project | Select | Keys from `config.yaml` | Last used |
| Model | Select | `models` from config, "default", "custom…" (free text) | Project default |
| Effort | Select | default, low, medium, high, xhigh, max | Project default |
| Permissions | Select | manual, acceptEdits, auto, dontAsk, plan (+ bypassPermissions only if enabled) | Project default |
| Allowed tools | Select + text | Presets: Read only (`Read, Grep, Glob`), Read and edit (+ `Edit, Write`), Read, edit and git (+ `Bash(git *)`), None, Custom… | None |
| Git worktree | Yes / No | | Yes |
| Start | Select | New session / Resume a session / Fork a session | New |
| Base session | Select | The task's earlier sessions. Shown only for Resume and Fork. | Latest |

**Page 3 — When**

| Field | Widget | Choices |
|---|---|---|
| When | Select | Save only / Run now / Once at a date and time / Repeat |
| Repeat | Select | Every day at HH:MM / Weekdays at HH:MM / Weekly on a day at HH:MM / Custom cron |
| If the machine was off | Select | Skip it / Run once when it is back |

**Last step — Preview.** `orch` shows the exact command it will run, in a box, and asks to confirm.

Checks before saving:

- Title and prompt are not empty. The project exists and its path exists. The cron line is valid. The model has no spaces.
- Permission `dontAsk` with no allowed tools is an error: "Never ask with no allowed tools means Claude can do nothing."
- A scheduled task with a permission other than `dontAsk` shows a hint: "This task will stop at Needs you when it needs approval."

Keys: `tab` and `shift+tab` move between fields. `ctrl+e` opens the editor. `ctrl+o` optimizes the prompt (M2). `esc` cancels (asks first if you typed something). `enter` on the last step saves.

**Optimize prompt (M2).** `ctrl+o` sends your draft to Claude and shows an improved version. You accept, edit or reject it. This is the only place `orch` uses `claude -p`:

```
claude -p --model <optimizer_model> --effort low --tools "" --no-session-persistence \
  --permission-prompts none --system-prompt "<improver text>"     (the draft goes in on stdin)
```

Improver text: "You improve prompts for a coding agent. Keep the user's goal and every constraint. Make these explicit: the goal, where in the code to look, what not to change, and how to check that the work is done. Do not add new requirements. Return only the improved prompt." It uses a small amount of subscription quota. If this call fails, the button shows the error and nothing else breaks.

## 7. How a task becomes a `claude` command

All of this lives in `internal/claudecli`. Commands run with the project path as the working directory and with `ANTHROPIC_API_KEY` removed. Every other variable passes through, including `CLAUDE_CONFIG_DIR` (your Omarchy `claude` wrapper sets it). `orch` passes every flag on every start and resume, because the docs say `--mcp-config`, `--settings`, `--allowedTools`, `--add-dir` and `--tools` are not restored on resume. Empty fields are left out.

`[common]` = `--model <model> --effort <effort> --permission-mode <permission> [--add-dir <dir>]... [--allowedTools "<tools>"]`

The prompt is always the last argument, after `--`. Without it, `--allowedTools` and `--add-dir` (they take a list) take the prompt as one more value, and a prompt that starts with `-` is read as a flag (checked with `claude` 2.1.341).

| Action | Command |
|---|---|
| Run, start `new` | `claude --bg --name <id>-<slug>-r<n> [common] "<prompt>"` |
| Run, start `resume` | `claude --resume <session-id> --bg [common] "<prompt>"` |
| Run, start `fork` | `claude --resume <base-session> --fork-session --bg [common] "<prompt>"` |
| Fork one session from the list | The `fork` command, with that session as base |
| Attach | `claude attach <short-id>`. This also restarts a stopped session. |
| Old chat | `claude --resume <session-id>`, when the session is not in `claude agents --json --all` |
| Watch, preview | `claude logs <short-id>`, every 2 seconds, with terminal color codes removed |
| Stop | `claude stop <short-id>` |
| Clean up | `claude rm <short-id>` |
| State of all sessions | `claude agents --json --all` |

Details:

- `isolate: false` adds `--settings '{"worktree":{"bgIsolation":"none"}}'`. The spike must confirm this works with `--bg`.
- After `claude --bg`, `orch` finds the new session by asking `claude agents --json` for the entry with that `name`. This gives `sessionId` and the short `id`. Parsing the text that `claude --bg` prints is only a fallback.
- A prompt is one argument, never through a shell. `orch` refuses prompts over 100 KB (`06-platforms.md`).
- `claude logs` works for background sessions only. For a session you started by hand, Home shows "Started by hand in another terminal" and no preview.

## 8. The screens

The full look (colors, symbols, sizes, states) is in `05-tui-design.md`. This section is what each screen does.

Tabs: `Home`, `Projects`, `Tasks`, then `Calendar` and `Learn` in M4. `1` to `5` or `[` and `]` switch tabs. `Home` shows a count of sessions that need you.

### Home: the dashboard

This is the screen you see when you start `orch`. It answers four questions at once.

| Section | What it shows | Source |
|---|---|---|
| Needs you | Sessions waiting for you: a permission, a question, an error | `state: blocked` |
| Running | Sessions that are working, with how long | `state: working` |
| Upcoming | The next 8 scheduled runs, with "in 14h" and the weekday and time | Computed from the `schedule` and `at` fields, even if the daemon is not running |
| Recent | Sessions that became ready, failed or stopped in the last 24 hours | `state: done`, `failed`, `stopped` |

The right pane is a **live preview** of the selected row:

- A Needs you, Running or Recent row: the last lines of `claude logs` for that session.
- An Upcoming row: the task prompt and settings, and "next run in 14h".
- A row with no live output: "Chat closed. Press enter to open it."

If the scheduler is not running, a banner says so. Upcoming rows stay visible.

| Key | Action |
|---|---|
| `↑ ↓`, `j k` | Move between rows |
| `enter` | Attach to the session (or, on an Upcoming row, open the task) |
| `w` | Watch: full-screen live output, refreshed every 2 seconds. `f` toggles follow. `enter` attaches. `esc` goes back. |
| `r` | Run the task now |
| `x` | Stop the session |
| `/` | Filter |

### Tasks

Left: all tasks, with a session count (`×3`). Right: details of the selected task.

The detail pane shows: state, settings, schedule and next run, the prompt, and **all sessions of the task**. Each session row shows: state symbol, run number, start time, trigger (manual, scheduled or linked), state word and short id. The list scrolls. Each row can be attached, watched and forked.

| Key | Action |
|---|---|
| `n` / `e` | New task / edit the selected task (the form) |
| `r` | Run the task now |
| `tab` | Move focus between the task list and its sessions list |
| `enter` | Attach to the selected session (the latest one when the task list has focus) |
| `w` | Watch the selected session |
| `f` | Run again as a fork of the selected session |
| `x` | Stop the selected session |
| `d` | Mark the task done (press again to undo) |
| `D` | Delete the task file (asks first). The chats stay in Claude. |
| `s` | Cycle the scope: All, Scheduled, Active, Done |
| `/` | Search titles and prompts |

### Calendar and Learn (M4)

Calendar: a week grid of scheduled runs and dated vault tasks. Learn: your tracks with their `next` text. Details are in `03-workflows.md`.

### Everywhere

`?` help. `ctrl+p` command palette. `esc` back. `q` quit. All actions are in the palette.

## 9. CLI commands

| Command | What it does | Milestone |
|---|---|---|
| `orch` | Opens the TUI | M2 |
| `orch task new` / `edit <id>` | The form, standalone | M1 |
| `orch task ls` | List tasks | M1 |
| `orch run <id>` | Run the task now | M1 |
| `orch sessions <id>` | List all sessions of a task with their state | M1 |
| `orch open <id> [run]` | Attach to a session of the task (the latest by default) | M1 |
| `orch logs <id> [run]` | Print the recent output of a session | M1 |
| `orch ls` | All Claude sessions, joined to tasks | M1 |
| `orch stop <id> [run]` | Stop a session | M1 |
| `orch doctor` | Check `claude`, login, trust, cleanup setting, folders, service environment | M1 |
| `orch daemon` | Run the scheduler in the foreground | M3 |
| `orch daemon install` / `uninstall` / `status` | Write or remove the service file for this system, with your `PATH` | M3 |
| `orch demo` | The screens with fake data (hidden from help) | M0b |

## 10. The daemon and the due-run rule (M3)

The daemon wakes every 30 seconds. It holds `daemon.lock` with a non-blocking `flock`. If the lock is taken, it exits.

The rule has no stored "next run". It is computed from the schedule and the runs file:

1. For each enabled task with a `schedule`: `due_time` is the latest cron tick that is not after now.
2. `last_line` is the time of the last line of the runs file. A skipped line counts.
3. The task is due when `due_time > last_line` and the age is allowed:
   - `catchup: skip`: `now - due_time <= 2 minutes`.
   - `catchup: run_once`: `now - due_time <= 24 hours`.
4. A task with `at` is due once, when `at <= now` and no line is newer than `at`.
5. Before starting, the daemon counts sessions that are `working` or `blocked`. At `max_live_sessions`, it waits for the next wake-up.
6. If `start` is `resume` and the base session is `working`, the run is skipped and a `skipped` line is written.

The same function gives the Upcoming list on Home: the next cron ticks after now, for all enabled tasks, sorted by time.

**Failures.** If the last two scheduled runs of a task ended `failed`, the daemon sets `enabled: false` in the task file and sends a notification. You turn it on again in the form.

**Cleanup.** Each day, for scheduled sessions that are `done`, `failed` or `stopped` and older than `cleanup_scheduled_after_days`, the daemon runs `claude rm <id>`. Claude refuses if the worktree has unpushed work. The chat stays and `claude --resume` still opens it.

**Notifications.** The daemon sends a system notification when a session of a task becomes `blocked`, `done` or `failed`. The first snapshot sends nothing. The TUI sends notifications only when the daemon is not running (it checks the lock), so you never get two.

**Service files.** `orch daemon install` writes the file for your system and saves your `PATH` and `CLAUDE_CONFIG_DIR` in it. A service manager must not kill the Claude sessions when `orch` restarts. The Claude supervisor may live in the service's process group, so the files must say "kill only the main process".

Linux, `~/.config/systemd/user/orch.service`:

```
[Unit]
Description=orch scheduler

[Service]
ExecStart=%h/.local/bin/orch daemon
Environment=PATH=<saved by orch daemon install>
KillMode=process
Restart=on-failure

[Install]
WantedBy=default.target
```

macOS, `~/Library/LaunchAgents/dev.orch.daemon.plist`: the same command and environment, plus `AbandonProcessGroup` set to true. See `06-platforms.md`, section 3.

## 11. Milestones

Each milestone ends with something you can use. After each one, I stop and you test it.

### M0 — Spike by hand (one evening, no Go)

Run these in a scratch git repository. Write the answers in `docs/spike-notes.md`. Each costs a few tokens.

**Starting and finding sessions**

1. `claude --bg --name spike-1 --model sonnet --effort low "say hi and stop"`. Do `--model`, `--effort` and `--name` work with `--bg`? Does `claude agents --json` show the session by name, with a `sessionId` and a short `id`?
2. `claude --resume <sessionId> --bg "say hi again"`. Is the id the same afterwards?
3. `claude --resume <sessionId> --fork-session --bg "say hi"`. Does it work?
4. `claude --bg --settings '{"worktree":{"bgIsolation":"none"}}' "say hi"`. Does it work?
5. `claude --bg --permission-mode dontAsk --allowedTools "Read" "create a file named x.txt"`. Does the session end by itself, with the edit refused, and not wait at `blocked`?
6. What happens when you resume a session that is still `working`?
7. In a folder you never trusted: what exactly does `claude --bg` print and return?

**Watching and attaching**

8. `claude logs <id>`: what does the output look like? Does it contain color codes? How many lines? Does it work on a finished session?
9. Does `claude attach <short-id>` work on a finished session? On one removed with `claude rm`? When does `claude --resume` take over?

**Services**

10. Start `claude --bg` from a service (`systemd-run --user --unit=spike-orch --property=KillMode=process`). Stop or restart that service. Does the session survive? Test again without `KillMode=process`.

**Other**

11. `env -u ANTHROPIC_API_KEY claude -p "say hi" --tools "" --no-session-persistence --system-prompt "Reply with one word."`. Does the optimize call work?
12. Try `hcom` for one hour. Does it already solve agent messaging?
13. Repeat checks 1 to 5 and 8 on a Mac. Add the launchd and Keychain checks from `06-platforms.md`, section 6.

If check 2, 3 or 8 fails, the plan changes. I will tell you before I build.

### M0b — Look and feel prototype (about one day)

Build the theme package, the key table and all screens from `05-tui-design.md` with fake data, including the Home dashboard and the sessions list. Run it with `orch demo`. You look at it in your terminal and tell me what to change, before any real logic exists.

Done when:

- [ ] Every screen in `05-tui-design.md`, section 10, renders at 60×16, 80×24, 100×30 and 140×40.
- [ ] The fake task with 3 sessions shows all 3 in its list. Moving between them updates the live preview.
- [ ] The theme follows Omarchy: Tokyo Night now, and `white` and `catppuccin-latte` after you switch, with no restart.
- [ ] `NO_COLOR=1` and `ORCH_ICONS=ascii` stay usable.
- [ ] The contrast test passes on all 24 Omarchy themes. Golden render tests pass.
- [ ] You approve the look. The review list is in `05-tui-design.md`, section 13.

### M1 — Tasks, form and commands (one weekend)

Build: config loading, task files, runs file, command builder, the `agents --json` parser, the standalone form, and the commands marked M1 in section 9.

Done when:

- [ ] `orch task new` opens the form. You write a prompt, choose model and effort, and see the command preview.
- [ ] Saving writes `T1-....md`. You can read it in an editor.
- [ ] `orch run T1` starts a background Claude session with the chosen model and effort. The runs file gets one line.
- [ ] Running the task three times gives three sessions. `orch sessions T1` lists all three with their state.
- [ ] `orch open T1 2` attaches to session 2. `orch logs T1 2` prints its recent output.
- [ ] `orch open T1` works after you stop the session, and after `claude rm` (it uses `--resume`).
- [ ] `orch stop T1` stops the latest session.
- [ ] `orch ls` shows your real Claude sessions next to their tasks.
- [ ] `orch doctor` passes, and warns about the 30-day cleanup setting and untrusted project folders.
- [ ] Unit tests pass: task round trip, command builder table, `agents --json` parser, id and run-number assignment, error rows for bad files.
- [ ] CI runs `go vet` and the tests on Ubuntu and macOS, and builds all four targets (`06-platforms.md`, section 5).

### M2 — The TUI (one weekend)

Build: Home, Tasks, Watch, the form inside the TUI, attach with `tea.ExecProcess`, polling, notifications, optimize prompt.

Done when:

- [ ] `orch` opens on Home. Needs you, Running, Upcoming and Recent show real data.
- [ ] Upcoming shows the next scheduled runs of your tasks, with "in 14h", even when the daemon is not running. A banner says the scheduler is off.
- [ ] Selecting a row on Home shows the live output of that session in the preview.
- [ ] `w` opens a full-screen live view that refreshes every 2 seconds. `esc` returns.
- [ ] In Tasks, a task with 3 sessions lists all 3. `enter` attaches to the selected one. `w` watches it. `f` forks it.
- [ ] After you leave an attached session, the TUI is back and its state is intact.
- [ ] A task with sessions working or waiting shows how many are live. Sessions orch did not start are not shown.
- [ ] `n`, `e`, `r`, `x`, `d`, `s`, `/` work as in section 8.
- [ ] A notification appears when a linked session becomes `blocked`, `done` or `failed`.
- [ ] `ctrl+o` in the form shows an improved prompt. You can accept or reject it.
- [ ] Editing a task file in nvim shows up in the TUI within a second.
- [ ] The TUI matches the approved M0b look. The golden render tests still pass with real data.

### M3 — Scheduler (one weekend)

Build: the daemon, the due-run rule, the live-session cap, the failure switch-off, cleanup, notifications from the daemon, templates, `orch daemon install`, daemon status in the TUI header.

Done when:

- [ ] A task with `schedule: "* * * * *"` starts a session every minute while the daemon runs, and not twice in one minute.
- [ ] Stopping the daemon for 10 minutes and starting it again follows `catchup`.
- [ ] A second `orch daemon` exits with a clear message.
- [ ] With 3 live sessions, a new scheduled run waits.
- [ ] A scheduled task with `start: resume` is skipped while its base session is working. The skip is in the runs file.
- [ ] Two failed scheduled runs in a row turn the schedule off and send a notification.
- [ ] Old finished scheduled sessions are removed from Claude's list after the set days. `orch open` still opens their chat.
- [ ] The form can schedule: once, daily, weekdays, weekly, custom cron.
- [ ] `orch daemon install` writes the right service file for the system. `orch doctor` confirms that `claude --version` works in the service environment.
- [ ] Restarting the service does not kill running sessions.
- [ ] Unit tests cover the due-run rule with a fake clock.

### M4 — Calendar, vault and learning (two weekends)

Build: Calendar tab (week grid of schedules and dated vault tasks), vault reader for task lines in daily notes, learning cards from `Tracks/*.md`, morning brief and weekly review as templates. Workflows are in `03-workflows.md`.

Done when:

- [ ] Calendar shows today and the week, with scheduled runs and vault tasks that have a date.
- [ ] A learning card shows the track's `next` text. Enter starts a session in the vault directory with that text as the first prompt.
- [ ] Vault writing stays off unless `vault.write: true`.

### M5 — Optional

Hooks for instant notifications. The agent-to-agent MCP server, after you try `hcom`. Codex driver. `.ics` export. Discord control.

## 12. Risks

| Risk | What reduces it |
|---|---|
| Claude Code changes flags (agent view is a research preview) | One package runs `claude`. `orch doctor`. Saved real outputs in tests. |
| Anthropic's rules change | Rules in `01-architecture.md`, section 5. Personal use only. |
| `--resume --bg` does not keep the session id, or `logs` is not what I expect | M0 checks 2, 3 and 8 decide this before M1. |
| Restarting the service kills the sessions | `KillMode=process` and `AbandonProcessGroup`. M0 check 10 and the M3 check. |
| `claude --bg` refuses an untrusted folder | `orch doctor` and a clear message with the fix. |
| Scheduled sessions pile up in Claude's list | `cleanup_scheduled_after_days`. |
| Chat is deleted after 30 days | `orch doctor` warning. Raise `cleanupPeriodDays`. |
| Too many parallel sessions use your quota | Live-session cap of 3. A failing schedule turns itself off. |
| A service cannot find `claude` (tiny `PATH`) | `orch daemon install` saves your `PATH` and `CLAUDE_CONFIG_DIR`. `orch doctor` checks it. |
| On macOS, a locked Keychain makes a scheduled run fail to log in | Test in M0. Show the authentication error as it is. |
| Something works on Linux and breaks on macOS | CI on both. POSIX-only test scripts. |
