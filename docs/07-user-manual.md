# 07 — User manual

This manual covers what works today: milestone M1 (commands) and M0b (the look prototype, `orch demo`). The real full-screen app (M2) is partly built (see section 9b). The scheduler (M3) is not built yet. When they are, this file grows.

`orch` is a task manager for Claude Code. You save a task: a prompt, a model, an effort level. You run it. `orch` starts a Claude Code background session. You can list, read, attach to and stop every session of the task.

`orch` keeps only the task and a list of session ids. Claude keeps the chat. `orch` uses your own `claude` login. It needs no API key.

## 1. Install

You need the `claude` program. Install the newest release with one line:

```
curl -fsSL https://raw.githubusercontent.com/mdhasnainali/agent-orchastrator/main/install.sh | sh
orch doctor
```

Or build from source with Go, in the project folder: `go build -o ~/.local/bin/orch ./cmd/orch`.

`orch update` installs the newest release. `orch update --check` only says if one exists. Once a day, `orch` prints a line when a new release is out. `ORCH_NO_UPDATE_CHECK=1` turns that off. Details: README, sections Install and Update.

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

A project can have more than one repo. Give each repo a name, and an optional `prefix` for branch and session names:

```yaml
projects:
  abc:
    repos:
      be:  { path: ~/work/abc/be }
      fe:  { path: ~/work/abc/fe, prefix: fe }
      ats: { path: ~/work/abc/ats, prefix: ats, layout: bare, remote: git@github.com:you/ats.git }   # layout (bare or clone) and remote are optional
```

In a task, `repos: [be, fe]` starts one session per repo. The lead repo gets the prompt: pick it in the form as "Prompt to" (`lead: fe` in the file; empty means the first repo). The others wait for its message, then the sessions talk to each other by session name. Names look like `add-login-a1b2` (no prefix) and `fe-add-login-a1b2`. When two repos have no prefix, the second one gets its repo name in front, so the names differ. A task can also have no project: set `dir: /some/folder` instead. `orch doctor` shows if each repo is a bare repo or a normal clone. If one session of a run fails to start, the whole run is undone: the sessions it already started are stopped and leave Claude's list, its lines leave the runs file, and the worktrees and branches made for it are removed. They hold no work yet. When you rename a repo in the project form, the tasks that use it get the new name in `repos:` and `lead:`; the folder and old runs stay. See docs/01-architecture.md, section 9b.

Open `claude` once in each project folder and accept the trust question. Without this, `claude --bg` stops with `Workspace not trusted`.

The install scripts write a starter `config.yaml` with the defaults and a short note on each setting. Run `orch config init` to write it yourself; it never overwrites a file. `orch config` prints where the file is.

Other settings you may change (all are optional):

| Setting | Default | Meaning |
|---|---|---|
| `tasks_dir` | `~/.config/orch/tasks` | Where task and goal files live. Before v0.5 they were in `~/.local/share/orch/tasks`; orch moves them once, by itself. |
| `max_live_sessions` | 3 | `orch run` refuses to start when this many of orch's own sessions are working. Sessions that wait for you, and Claude sessions orch did not start, do not count. |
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

- **Start from.** (New tasks, when you have templates.) Pick a saved prompt, or Blank. While the prompt is empty or still the template's own text, it changes with your choice; Blank empties it. If you wrote your own text, a popup asks before it is replaced. The default is No, which keeps your text and the old choice.
- **Title** and **Prompt.** Press `ctrl+e` to write the prompt in your editor. Press `ctrl+o` to ask Claude to improve it (uses a little quota). Press `ctrl+o` again to get your own text back.
- **Project, Model, Effort, Permission, Allowed tools, Git worktree.** Pick with `←` `→`. When you change the project, the model, effort and permission you did not touch move to that project's settings.
- **When.** Save only, Run now, Once, or Repeat. Once asks for a date and time; a new time must be later than now, or it would never run. Repeat asks for every day, weekdays, every week (with the day) or your own cron line, then the time. "If missed" says what to do with a run that was missed because the machine was off.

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
| `orch task rm T1` | Delete the task for good. It asks first; `-y` does not ask. |
| `orch ls` | Every Claude session on this machine, with the task that started it. A `-` means you started it by hand. |
| `orch doctor` | Check `claude`, login, config, projects and the 30-day chat cleanup. |

## 6. The files

A task is one Markdown file, for example `~/.config/orch/tasks/t1-fix-flaky-test.md`. Deleting is for good. A task: its sessions are stopped and leave Claude's list (Claude keeps the chats, and keeps a session whose worktree has unpushed work), then its file, runs file and reports are removed. A goal also takes its plan task; the goal folder stays. A project: its entry leaves `config.yaml`; the repo folders stay. A deleted task's id is never used again (`tasks/.last-id`). Files that older versions marked `deleted:` stay hidden. The settings are at the top. The prompt is the body. You can edit it by hand in any editor. The format is in `04-implementation-plan.md`, section 4.

Next to it is `T1.runs.jsonl`. One line per run. It holds ids, never chat text. The one exception is a tweak run: its line also keeps the prompt you typed, so you can read every prompt version later. Do not edit it. `orch` uses it to find the sessions of a task.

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
| `N orch sessions are already working` | Wait, or stop one with `orch stop`. Or raise `max_live_sessions`. |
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
| `1` to `5`, `[` `]` | Switch tab: Home, Projects, Tasks, Calendar, Goals |
| `↑ ↓` or `j k` | Move |
| `w` | Watch: full-screen live output. `f` follow, `esc` back |
| `x` | Stop a session. A popup asks first. The default is No |
| `D` | Delete a task for good: its sessions, file, runs and reports. A popup asks first. Its chats stay in Claude |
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

- **Footer.** The keys of the screen you are on. On a wide window, the right end shows how many tokens today's sessions used.
- **Home.** The board, or the Activity list. `v` switches between them. The header line at the top shows how many sessions need you and how many run. Each board card shows the title, the task id, the project, how many times it ran, and its state.
  - **Board.** Four columns: To do, Working, Review, Done. Each task is one card. The card shows the id and the project in its border, then the title, a state line, and the model, effort, prompt version and number of runs. Tasks that repeat (a cron schedule) never show on the board; find them in the list view and on the Tasks tab. `←` `→` pick a column, `↑` `↓` pick a card, `enter` opens the task page. On a window under 100 columns, the board shows one column at a time, with all four named on top.
    - **To do**: tasks that did not run yet, and tasks you sent back with `t`. A task with a set time (`at:`) shows `◆` and the time. A task that already ran shows `↺ ran 2×`.
    - **Working**: tasks with a session that works or waits for you. The ones that need you come first, with `▲`.
    - **Review**: a run ended and you did not accept it yet. The state line says how the last run ended: `✓ finished`, `✗ failed` or `■ stopped`.
    - **Done**: tasks you marked done with `d`, newest run first.
  - **Activity list.** Needs you, Running, Upcoming (the next 8 scheduled runs, computed from your cron lines) and Recent (last 24 hours). Sessions that orch did not start are not shown. On a window 100 columns wide or more, the right side has a Projects panel (projects that need you first, then busy ones, each with its running count and next run; tasks with no project get a "no project" row) above the live output from `claude logs`. For a session that is done, that pane shows its numbers and Claude's last reply instead, because `claude logs` of a closed chat is only raw screen text.
- **Tasks.** All tasks, with all sessions of the selected task. Press `enter` on a task to open its page:
  - **Usage** of all its sessions added up: how many sessions, the models that answered, replies and tool calls, total time, tokens (input, output, cache read, cache write), and how full the context window was at the last reply of the selected session.
  - **The session table**: one row per run, with its state, model, tokens, context use (`CTX`) and time.
  - **Below the table**, the same numbers for the selected session, plus its branch, its folder and Claude's last reply.

  On the page, `↑` `↓` pick a session, `a` attaches to it, `c` tweaks it, `x` stops it (asks first), `w` watches it, `f` forks it, `r` runs the task again, `P` shows every prompt version, and `esc` goes back. When a task has tweaks, the prompt box shows the newest version, and the line under the table says which version the selected run got.

  The numbers come from the session files that Claude Code keeps in `~/.claude/projects/` (or `$CLAUDE_CONFIG_DIR/projects/`). A session whose file is gone shows `—`. The files do not say how big the context window was, so orch measures against 200k, or 1M once the context is bigger than 200k.

**Review, then done.** A task that does not repeat moves to Review when a run starts (the task file gets `status: review`). When the run ends, look at the result. Then pick one:

1. It is good: press `d`. The task goes to Done. `d` on a done task takes it back to Review (or to To do if it never ran).
2. It needs a change: press `c` to tweak it. Pick what each session does, write the new prompt, and press Send. The task goes to Working, and back to Review when the run ends.
3. Do it later: press `t`. The task goes back to To do, with the `↺ ran` mark.

**Tweak.** The box lists one row per session: for a project task, the newest session of each repo the task uses (a task with 2 of the project's 5 repos shows 2 rows). Each row shows the run, the state and `ctx`, how full that session's context window is. Use it to pick one way per row with `←` `→`:

- **Continue**: the same session goes on (`claude --resume <id> --bg`, same session id). It keeps everything it knows, and its context keeps growing.
- **New**: a fresh session with an empty context, in the same folder. It is told the task prompt and that earlier work is in the folder.
- **Skip**: this session gets nothing and does not run.

With two sessions or more, **Prompt to** picks the one that gets your prompt; the row shows `← prompt`. It also gets the names of the other picked sessions. Those start first and wait for its message, then the sessions talk to each other, as in a first run. A line under "Prompt to" says what Send will do, for example "be (continue) gets the prompt; fe (new) waits for its message". The prompt cannot go to a session on Skip.

`tab` moves from the rows to "Prompt to", the prompt, then `[ Send ]` and `[ Cancel ]`; `enter` presses a button. All picked sessions start as one new run, in their own folders (the worktree of each repo). A row whose session still works or waits for you starts on Skip, and Continue is refused for it; pick New, or wait. `esc` with text in the box asks first. On a small window the box hides its help lines, so Send stays on screen.

**Prompt versions.** v1 is the task prompt. Each tweak adds the next version, v2, v3 and so on. Press `P` to see all of them in full, each with its run, the way it was sent (continue or new) and the time. A tweak that went to two repos is one version. The tweak prompts are kept in the runs file, so they stay after Claude cleans up old sessions. v1 is read from the task file, so if you edit the task prompt later, v1 shows the new text.

Keys that act on real data:

| Key | Action |
|---|---|
| `enter` | Open. On the Home board, it opens the task page of the card. In the Home list, it opens the task page of the row, with that session selected. On the Tasks list, it opens the task page. `enter` never attaches. |
| `v` | Home: switch between the board and the list |
| `a` | Attach to the session: its chat fills the terminal. A session Claude no longer lists opens with `claude --resume`. |
| `ctrl+]` or `ctrl+z` | Inside an attached session: detach and go back to `orch`. A background session keeps running; press `a` to attach again. A chat opened with `--resume` is closed (its conversation is kept). |
| `r` | Run the task now |
| `f` | Tasks and board: run again as a fork of the selected session, with the task prompt |
| `c` | Tweak: send a new prompt to the task's sessions, one way per repo (Continue, New or Skip), and pick which one gets the prompt |
| `P` | Show every prompt version of the task |
| `x` | Stop the session (asks first) |
| `n` / `e` | New task / edit task. The form opens in the app. |
| `d` | Tasks and board: mark the task done. On a done task: back to Review (To do if it never ran) |
| `t` | Tasks and board: move the task back to To do |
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
- At most `max_live_sessions` sessions work at the same time. A due task waits, and you get one notification. If no session is free before its time is over, a skipped line is written to the runs file.
- A run that did not start (skipped, or the start failed) sends a notification and shows in red on the task page.
- The daemon reads `config.yaml` again at every wake-up, so a project you add is known at once.
- A task with `start: resume` is skipped while its base session is working. The skip is written to the runs file.
- Two failed scheduled runs in a row turn the schedule off and send a notification. Turn it on again in the form: a save starts the count from zero, so only failures after it count.
- Each day, finished scheduled sessions older than `cleanup_scheduled_after_days` are removed from Claude's list with `claude rm`. The chat stays.
- When the daemon runs, it sends the notifications. The app sends none.

`orch doctor` shows the scheduler state and checks that `claude` works with the PATH saved in the service file.

## 9d. Templates and prompt improvement

`orch template init` writes two starter prompts (`morning-brief`, `weekly-review`) into `~/.config/orch/templates/`. Any `*.md` file there is a template. The first field of the form, "Start from", lists them.

In the form, `ctrl+o` sends your draft to `claude -p` (uses a little quota) and puts the result in the prompt box. Press `ctrl+o` again to get your own text back.

## 9d2. Projects tab

Press `2`. The list is short on purpose: one row per project with the number of repos and tasks, what is busy now (`▲` needs you, `●` working), the last activity, the last finished run and the next planned run. Narrow windows drop the less important columns. "Last finished" is the start time of the latest run that ended well, because Claude does not say when a run ended.

| Key | Action |
|---|---|
| `↑ ↓` or `j k` | Pick a project |
| `enter` | Open the project page |
| `n` | New project |
| `e` | Edit the selected project |
| `x` | Delete it for good: it leaves `config.yaml`. A popup asks first. The default is No. Your repo folders are not touched |

**The project page** has a summary on top (task counts, activity dates, defaults, and every repo with `bare` or `clone`, its folder and prefix; a folder that is gone shows `missing` in red). Below it are the tasks of this project. They work like the Tasks tab: `→` opens a task, `enter` attaches, `w` watches, `r` runs, `f` forks, `e` edits the task, `d` marks it done. Extra keys:

| Key | Action |
|---|---|
| `n` | New task. The project is already filled in |
| `p` | Edit this project (same editor as the list) |
| `esc` | Back to the project list |

The editor is a form. Fill in the name, pick the defaults for new tasks, and add repos. For each repo:

- **Source.** `Local folder`: type the folder of a repo that is already on this machine. `Remote URL`: type a git URL (`git@github.com:you/app.git` or `https://…`) and the folder to clone into. When you save, git clones the URL if the folder is missing or empty. If the folder already has files, it is used as it is. The clone runs in your terminal, so git can ask for a password or a host key.
- **Worktrunk.** `Yes`: the repo is a bare repo with one folder per branch, and every run makes its worktree with `wt`. A new remote is cloned that way. `No`: a normal repo with one checkout; a plain folder that is not a git repo also uses `No` and runs in place. Every repo answers this question. A repo with no `layout:` in `config.yaml` is detected when the form opens.
- **After you save, for a Worktrunk repo.** If the repo is new in the project or was just cloned, orch runs `wt switch <default branch> --no-cd` to make the worktree of the default branch (no agent runs), then starts `claude` inside that folder. Claude asks its first questions there, for example "do you trust this folder". Accept, then leave Claude (`/exit`) to go back to orch. `wt` asks before it runs hooks that a new clone brings. Worktrees of a bare repo in a `.git` folder are made as `<folder>/<branch>`.
- **Prefix.** Optional. Branch and session names start with it.

`+ Add repo` adds another repo. `Remove this repo` removes one. A project with one repo can leave the repo name empty: it is called `main`. Move with `tab`, change a choice with `←` `→`, and press Save. `esc` with changes asks you to press `esc` again to discard. A save checks the name, the folders, the URL, the prefix and the layout, and moves the cursor to the first row with a problem. Only the `projects:` part of `config.yaml` changes. Your other settings stay.

Tasks with no project are not on this tab. Find them on the Tasks tab.

The scheduler (`orch daemon`) reads `config.yaml` once, when it starts. After you add a project, restart it before a scheduled task uses that project.

## 9e. Calendar and book goals

- **Calendar** tab: two views. Press `v` to switch.
  - **Month.** A grid of the month. Each day is a tile. The more items a day has, the stronger the tile color. Under the number you see the counts: `◆` planned runs, `✓` runs that finished, `✗` runs that failed. On a tall window each tile also lists its first items. The selected day is framed, and its full list is in the Day panel (wide window) or under the grid (narrow window).
  - **List.** Days in order, each with its items, time and "in 11h". `enter` on an item opens its task.
  - Keys: `←` `↑` `↓` `→` move by day or week, `,` and `.` (or `pgup` `pgdn`) change month, `t` goes to today, `enter` in the month view (or `o` in both views) opens the Tasks tab with only the tasks that run on the selected day (`esc` goes back to the calendar), `v` switches to the list, and `n` starts a new task for the selected day.
  - Planned runs come from your cron lines. Finished runs come from your sessions.
- **Goals** tab (`5`): press `n` to make a book goal, `o` to read past lessons and quizzes with their scores, `a` to answer its session, `p` to pause it, `g` to edit its rules. From the terminal: `orch goal new <folder> --pdf <book.pdf> --every 1 --at 08:00`, `orch goal ls`, `orch goal pause` and `orch goal resume`. A goal is a folder and a task that teaches you the book one part at a time. Each part ends with a quiz, and the next part opens only after you pass. Everything is saved as Markdown in the folder. See `08-goals-and-discord.md`.
- **Discord.** Set `discord.token_file` and `discord.default_channel` in `config.yaml`, and `discord_channel` on a project if it should have its own channel. Run `orch discord test`, then restart the scheduler. Each task gets one thread, and every message starts with a tag like `[T12 run 5]`. Set `discord.user_id` to your Discord user id to answer in threads and use commands such as `!tasks`, `!run T12` and `!new`; send `!help` to see them. Setup steps are in `08-goals-and-discord.md`.

## 9e2. Reports and heads-up

Every task session (not goals) gets one extra rule, through `--append-system-prompt`: end the last reply with a `## Summary`, a `## Corner cases` list and a `## Heads up` list, written for a developer who will not read the code. The summary is about behavior and design, never files: how the app behaved before and how it behaves now, and any new pattern, component or responsibility ("a new PaymentAdapter now owns talking to Stripe"), in 3 to 6 lines. Corner cases: what the change handles and what it does not. Heads up: risks, follow-ups, what was not checked.

When a run finishes, orch copies them into two Markdown files:

- `~/.config/orch/tasks/reports/T12.md`: one section per finished run, with its summary, corner cases and heads-up.
- `~/.config/orch/tasks/reports/T12-heads-up.md`: only the heads-up items, newest last.

The daemon writes them. When the daemon is off, the TUI writes them. A run is written once; a reply that continues a session adds a new section. If Claude wrote no summary, the section keeps its last reply instead.

To read them: open a task (`enter`) and press `o`. The reader shows the Markdown properly drawn: headings, bold, lists, code and tables. The same reader shows a goal's lessons and quizzes (Goals tab, `o`).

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
