# 01 — Architecture

Working name: `orch`. Status: final draft, waiting for your approval. Written 2026-12-13.
Facts here were checked against Claude Code 2.1.341 on your machine and Anthropic's docs on the same day.

## 1. The idea in one paragraph

`orch` is a task manager and dashboard for the real `claude` program. You write a task: a prompt, a model, an effort level, and optionally a schedule. `orch` saves it as a small text file. When the task runs, `orch` starts a Claude Code background session. The dashboard shows what needs you, what is running, and what is coming up. You can watch any session live, or attach to it, and Claude itself shows the chat. `orch` never stores chat text. You use your own subscription and no API key.

## 2. What `orch` stores, and what it does not

| Thing | Who keeps it | Where |
|---|---|---|
| Task: title, prompt, model, effort, permissions, schedule | `orch` | One Markdown file per task |
| Which sessions a task started (many per task) | `orch` | One small `.runs.jsonl` file per task: ids, plus the prompt of each tweak run |
| Chat history | Claude Code | `~/.claude/projects/...` |
| Is a session working, blocked, done or failed | Claude Code | Asked live: `claude agents --json --all` |
| Live output of a session | Claude Code | Asked live: `claude logs <id>` |
| Login and token | Claude Code | `orch` never touches it |

There is no database. You can read, edit, search and back up every task file with normal tools.

## 3. One decision that shapes everything: every task is a background session

Every run, manual or scheduled, starts with `claude --bg`. There is no second way to run a task.

Why:

1. **You can attach to any session and see what is happening.** `claude attach` and `claude logs` work only on background sessions. A one-shot `claude -p` run cannot be attached to.
2. **One source of state.** `claude agents --json` shows every session. `orch` does not need to read output streams or count exit codes.
3. **Safer for your subscription.** Anthropic's docs say `--bare` "will become the default for `-p` in a future release", and bare mode ignores your login. Background sessions use "the same stored credentials as your interactive sessions". `orch` uses `-p` in one place only: the optional "optimize prompt" button.
4. **Fewer parts.** No stream reader, no cost parser, no rate-limit parser.

Costs, and how the plan handles them:

- `claude --bg` needs the folder to be trusted. In a script it fails with `Workspace not trusted`. `orch` shows the fix: "Open `claude` once in this folder and accept the trust question."
- An unattended task must not wait for a permission answer forever. A scheduled task uses the permission mode `dontAsk` plus an allow list of tools. It then refuses what it may not do, and ends. If you choose a different mode, the task may stop at `Needs you`, and that is fine.
- Finished sessions pile up in Claude's list. `orch` can remove old scheduled ones with `claude rm`. The chat stays, and `claude --resume` still opens it.
- Idle background sessions stop their process after about an hour. The chat stays on disk, and `claude attach` brings the session back.

## 4. What Claude Code already does

| Feature | Command | Use in `orch` |
|---|---|---|
| Start a background session | `claude --bg --name <name> "<prompt>"` | Every run |
| List sessions | `claude agents --json [--all] [--cwd <path>]` | All state. It also lists sessions you opened by hand. |
| Attach | `claude attach <id or name>` | Open any session. A stopped one is restarted. |
| Live output | `claude logs <id or name>` | The Watch view and the preview |
| Stop, remove | `claude stop <id>`, `claude rm <id>` | Stop a task, clean up |
| Resume | `claude --resume <session-id>` | Open old chat, or continue it |
| Fork | `claude --resume <id> --fork-session` | Copy a session into a new one |
| Worktree | A `--bg` session moves into its own git worktree before it edits | Built in |
| One-shot run | `claude -p ...` | Only for "optimize prompt" |
| Cron in a session | `/loop`, `CronCreate` | Not used. Works only while a session is open. Expires in 30 days. |
| Agent teams, channels, hooks | Experimental or preview features | Later, if you want them |

Notes from `claude --help` and `claude daemon --help` on your machine:

- A background supervisor runs the sessions. It starts on demand and exits when no client is connected and no background session is running. "Service install is disabled in this version."
- `claude logs` works for background sessions only. A session you started by hand in another terminal cannot be watched or attached from `orch`. It is listed as "started by hand".

What Claude Code does not have, and `orch` adds:

1. A task with a saved prompt and launch settings, linked to all of its sessions.
2. A prompt form: write the prompt, choose model, effort and permissions, then run now or schedule.
3. A dashboard: what needs you, what is running, what is coming up, what just finished, with a live preview.
4. A scheduler that runs on your own machine (macOS or Linux) and survives restarts.
5. One place that joins your vault tasks, learning tracks and agent sessions (later).

## 5. Your subscription: read this first

Anthropic's legal page (https://code.claude.com/docs/en/legal-and-compliance) says:

- "Anthropic does not permit third-party developers to … route requests through Free, Pro, Max, or Ultra plan credentials on behalf of their users."
- Developers "may not collect, store, or intermediate Claude.ai credentials or session tokens".
- But it does not prevent "an end user from signing in to the unmodified Claude Code binary with their own Claude subscription".

The Agent SDK docs say to use an API key with the SDK. So we do not use the SDK.

My reading: you run the unmodified `claude` program, with your own login, on your own machine, for your own work. `orch` only starts it. I cannot give you a legal guarantee. The docs never say plainly that a wrapper is allowed. Read the page once yourself.

Rules `orch` follows:

1. Never read, copy or move your login token (`~/.claude/.credentials.json`, keychain).
2. Never use the Agent SDK. Never call Anthropic's HTTP API.
3. Remove `ANTHROPIC_API_KEY` from every child process. In `-p` mode "the key is always used when present". One stray key would bill your API account.
4. Never pass `--bare`.
5. Personal use only. One person, one machine.
6. Respect usage limits. Anthropic says limits "assume ordinary, individual usage". Ten parallel agents use quota about ten times as fast. `orch` has a cap on live sessions (default 3).

## 6. What `orch` will not build

- No chat window and no terminal emulator. Claude shows its own chat.
- No database and no copy of chat text.
- No agent loop, no Agent SDK, no API client.
- No second task system for personal tasks. Your Obsidian vault stays the source of truth.
- No Codex support in v1. One package builds the commands, so it can come later.
- No web UI. No Google Calendar sync. A `.ics` export may come later.
- No parsing of Claude's transcript files. The docs say their format "changes between versions".

## 7. The big picture

```
 You
  |
  +--> orch (TUI: Home, Projects, Tasks, Calendar, Learn)
  +--> orch run / ls / sessions ...
          |
          v
   tasks folder  (T12-fix-flaky-test.md + T12.runs.jsonl)  <----+
          |                                                     |
          |                                          orch daemon (M3)
          v                                          starts due tasks, notifies
   claude CLI  (the real binary, your login)  <-----------------+
     |  claude --bg / attach / logs / stop / rm / --resume
     v
   Claude supervisor  -->  background sessions  -->  chat in ~/.claude/projects/...
```

The TUI and the daemon are two separate programs. They share only the tasks folder. They need no socket between them. Both ask `claude agents --json` for live state.

## 8. Components

**TUI and CLI.** One binary, `orch`. With no arguments it opens the TUI. To attach, the TUI pauses itself, runs `claude attach <id>` in your terminal, and returns when you leave.

**Task store.** A folder of Markdown files. The format is in `04-implementation-plan.md`. A file watcher reloads changes, so edits in nvim or Obsidian show up at once.

**Command builder.** One Go package, `internal/claudecli`. It is the only code that runs `claude`. It turns a task into a command line and parses `claude agents --json`. When Claude Code changes a flag, you fix one place.

**Daemon (milestone M3).** The same binary, `orch daemon`. It wakes every 30 seconds, finds scheduled tasks that are due, and starts them. It sends desktop notifications and cleans up old scheduled sessions. It holds a lock file, so only one daemon runs. Linux uses systemd. macOS uses launchd.

**Vault adapter (milestone M4).** Reads task lines and `Tracks/` notes from your Obsidian vault. Writes single lines only when you turn writing on.

## 9. Starting a session: new, resume or fork

Every task has a `start` field.

| Start | Claude flags | Use it when | Cost |
|---|---|---|---|
| `new` | none | Unrelated work. Reports. Most scheduled tasks. | Clean context. |
| `resume` | `--resume <id>` | The same task continues tomorrow. | Long context. Claude compacts it. |
| `fork` | `--resume <id> --fork-session` | Try a second idea. Start every daily job from one prepared base session. | Context is copied. The original is unchanged. |

One lock rule. The docs warn that two processes on one session write to one transcript and "messages from one of them can be missing". So `orch` never resumes a session that is still `working`. A manual run asks you to fork instead. A scheduled run is skipped, and the skip is written to the runs file.

A task can have many sessions: each manual run, each scheduled run, each fork, and each hand-started session you link to it. All of them are listed on the task.

## 9b. Projects, repos and sessions

A project is a name for one or more git repos. A task may have no project; then it has its own `dir` and runs there. Daily summaries are this kind.

A task with a project picks its repos in `repos:`. A run starts one session per repo, and each session gets its own worktree on a new branch. The branch name and the session name are the same: `[prefix-]<task-slug>-<hash>`. The prefix is set per repo in `config.yaml`. The hash is 4 random hex characters, and all sessions of one run share it. Sessions find each other by name, so two names in one run must differ: when two repos have no prefix, the second one gets its repo name in front (`fe-add-login-a1b2`). The runs file stores `repo`, `name` and `dir` for each session, so a branch maps back to its task and run.

The lead is the repo in `lead:` (the form calls it "Prompt to"), or the first repo in `repos:` when `lead:` is empty. It gets the task prompt plus the names and folders of the other sessions. The others get a short fixed prompt: do nothing until the lead writes to you. Claude sessions can message each other by session name, so the lead gives the work out. Reason for a fixed prompt: a background session needs some prompt to start. The peers start first and the lead last, so the peers already exist when the lead looks for them.

Two repo layouts. `orch` detects the layout of each repo; `layout:` in the repo config overrides it.

| Layout | How to tell | How `orch` makes a worktree |
|---|---|---|
| `bare` | `git -C "$(git rev-parse --git-common-dir)" rev-parse --is-bare-repository` prints `true`. The repo is a `.git` folder with one folder per branch next to it. | `wt switch --create <name> --no-cd --yes` (worktrunk). Always, even when the task has `isolate: false`, because the repo root has no checkout. |
| `clone` | The same command prints `false`. | `git worktree add -b <name> <repo>/.claude/worktrees/<name>`, only when the task has `isolate: true`. |

An explicit `layout: clone` on a folder that is not a git repo runs in place. A repo can also have a `remote:` git URL. The Projects form clones it into `path` when the folder is missing or empty, and for a worktrunk repo it then makes the default-branch worktree with `wt` and starts `claude` in it. For a bare repo in a `.git` folder, orch passes `WORKTRUNK_WORKTREE_PATH` to `wt`, so a worktree is `<folder>/<branch>`. A run never clones: the folder must exist. A folder that is not a git repo runs in place, with the same naming. `orch doctor` shows the layout of every repo.

Known limits:
- A run that fails part way leaves the worktrees it already made. The error lists them. Remove them with `wt remove <branch>` (bare) or `git worktree remove` (clone).
- `wt` project hooks (install, copy `.env`) run on the first start, so a first run can take minutes. `orch` waits up to 10 minutes.
- A task's own `start: resume` or `start: fork` starts one session only, in the folder of the session it continues.

A tweak works on the sessions a task already has. For each repo it takes the newest session, and you pick Continue (`claude --resume <id> --bg`: the same session id goes on), New (a fresh session in the same folder, with the task prompt and a note that earlier work is there) or Skip. It uses the same lead rule as a first run: the session you pick in "Prompt to" gets your prompt and the names of the other picked sessions; those start first and wait for its message. A skipped session does not run, so the lead is not told about it. A continue writes a new runs line with the same session id; the older line then shows "continued in run N" and is not counted twice.

## 10. Main flows

**A. Write a task and run it**

1. You open the form (`n` in the TUI, or `orch task new`).
2. You write the prompt. You choose project, model, effort, permissions and when to run.
3. `orch` shows the exact `claude` command it will run. You confirm.
4. `orch` saves the task file and runs: `claude --bg --name T12-fix-flaky-test-r1 --model sonnet --effort high "<prompt>"`, inside the project directory.
5. `orch` finds the new session in `claude agents --json` by name, and appends a line to `T12.runs.jsonl`.
6. The Home dashboard shows it under Running. When it needs you, it moves to Needs you and you get a notification.

**B. Look at a session: watch, attach or read old chat**

1. Select a task, then a session in its list. Or select a row on Home.
2. **Preview.** The right pane shows the last lines of `claude logs <id>`, refreshed every 2 seconds. You see what is happening without leaving `orch`.
3. **Watch (`w`).** A full-screen live view of the same output. `esc` goes back.
4. **Attach (`enter`).** `orch` runs `claude attach <short-id>`. You are in the real session and can answer a question. A stopped session is restarted. When you leave, you return to `orch`.
5. **Old chat.** If the session is no longer in Claude's list, `orch` runs `claude --resume <session-id>`. Claude shows the whole chat. If Claude already deleted it, `orch` says "Chat expired".

**C. Scheduled run (M3)**

1. The daemon wakes. For each enabled task with a `schedule`, it checks whether a run is due and not yet done. The rule is in `04-implementation-plan.md`.
2. It checks the live-session cap. It checks that the session to resume, if any, is not busy.
3. It starts the task exactly like flow A, with trigger `schedule`.
4. It sends a notification when the session becomes `blocked`, `done` or `failed`.
5. If the last two scheduled runs of a task failed, the daemon turns the schedule off and tells you.

**D. Send a message to a running session**

The docs show no command that types into a live session from outside. Two ways work: attach and type, or `claude --resume <id> --bg "<message>"`, which continues the session under the same id when it can. The first spike checks the second way.

## 11. Safety and limits

- **Live-session cap.** Default 3 (`working` or `blocked`). Change it in `config.yaml`.
- **Permissions.** Each task has its own mode. Scheduled tasks default to `dontAsk` plus an allow list. `bypassPermissions` is hidden unless you turn it on in `config.yaml`.
- **Vault writes.** Off by default. Single line, temp file, rename.
- **History retention.** Claude deletes transcripts after 30 days by default (`cleanupPeriodDays`). You want chat history "anytime", so raise it in the Claude settings. `orch doctor` warns you if it is still the default.
- **Version drift.** Agent view is a research preview. `orch doctor` runs only free commands and checks the output shape.

## 12. What goes wrong, and what `orch` does

| Problem | What `orch` does |
|---|---|
| Task file has a typo in the frontmatter | The task shows as an error row with the message. Nothing crashes. |
| Project path does not exist | The run is refused with a clear message. |
| `Workspace not trusted` | Show: "Open `claude` once in this folder and accept the trust question." |
| Session waits for a permission answer | State `blocked`. It moves to Needs you. Notification. |
| Machine was asleep at schedule time | The task's `catchup` field decides: `skip` or `run_once`. |
| A scheduled task fails twice in a row | The schedule is turned off. Notification. |
| Live cap reached | A scheduled run waits for the next wake-up. A manual run shows a message. |
| `claude` was updated and a flag changed | `orch doctor` fails. Only `internal/claudecli` needs a fix. |
| Transcript was cleaned up | "Chat expired". The task and its prompt stay. |
| Two things try to resume one session | The lock refuses the second. |
| Scheduler is not running | A banner on Home: "Scheduled tasks will not start." |

## 13. Later, only if you want it

- Hooks, for instant notifications instead of polling.
- An MCP server so two agents can message each other. Try `hcom` (https://github.com/aannoo/hcom) first. I think "harder core" in your note means `hcom`.
- Codex driver. `.ics` export. Discord control through Claude's native channels.
