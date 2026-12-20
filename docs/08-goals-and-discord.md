# Goals and Discord

This file is the plan for book goals (built) and the Discord bot (built). Book goals replace the old Learn tab and all vault code.

## 1. Book goals

A goal is one folder and one task. The folder holds the book and every file the tutor writes. The task starts a session on a schedule. Each session starts fresh: the files are the only memory between sessions.

### Make one

In the app: press `5` for the Goals tab, then `n`. The form asks for a title, a folder, the book PDF, your instructions (optional, many lines: what you know, what to skip, what to focus on), how often, the time and the model. The instructions go into `GOAL.md` under "Notes for the tutor", so the plan session and every later session follow them; change them there later with `g`. It checks the folder and the PDF as you type. "Plan now" starts the first session when you save.

From the terminal:

```sh
orch goal new ~/goals/clean-code --pdf ~/Downloads/clean-code.pdf --every 1 --at 08:00
orch run T13      # the plan task (the goal is T12); it makes the plan with you
orch open T13     # answer it until you approve the plan
```

- `--every` is the number of days between sessions: `1` is daily, `7` is weekly on today's weekday. Other numbers use the cron day step `*/N`, which restarts on the 1st of each month. The "New part every" rule in `GOAL.md` still decides if a new part opens.
- `--at` is the time, `hh:mm`. `--title`, `--model` and `--effort` are optional.
- One folder has one goal. Running it on a folder that already has a goal stops with an error. Delete that goal first (`orch task rm T12`) to make it again; `book.pdf` and `GOAL.md` are kept.

The task uses `permission: dontAsk` with only `Read`, `Write`, `Edit`, `Glob` and `Grep`, and `isolate: false`. So a scheduled session never stops for an approval, and it cannot run shell commands.

### Manage goals

The Goals tab lists every goal with its progress bar, state (`no plan yet`, `reading`, `quiz`, `passed`, `failed`, `finished`), last score, whether a session works or needs you, and the next session. Below the list, the selected goal shows its folder, schedule, rules, the plan with the current part marked `▸`, and the last results.

| Key | What it does |
|---|---|
| `o` | Read the goal's files: plan, results, and per part the lesson, each quiz (date, try, score, PASS or FAIL), weak points and re-teach notes. `enter` opens a file, `↑↓` and `space` scroll, `esc` goes back |
| `n` | New goal |
| `enter` | Open the task page: every session, its output, tweak and fork. `esc` comes back to Goals |
| `a` | Attach to the newest session, to answer it |
| `r` | Start a session now. If the plan task was deleted, it makes a new one first |
| `p` | Pause or resume the scheduled sessions |
| `g` | Edit `GOAL.md` in your editor |
| `e` | Edit the task: model, effort, schedule |
| `x` | Stop the newest session |
| `D` | Delete the goal for good, with its plan task, runs and sessions. The goal folder and your notes stay |

While the plan is not done, `enter`, `a`, `r` and `x` act on the plan task, not on the goal.

The same from the terminal: `orch goal ls`, `orch goal pause T12`, `orch goal resume T12`, `orch task rm T12`, plus the usual `orch run`, `orch open` and `orch stop`.

### Folder layout

```
~/goals/clean-code/
├── book.pdf
├── GOAL.md        your rules: questions per quiz, batch size, pass mark, days between parts, notes
├── PLAN.md        the parts with page ranges; a box is ticked when you pass
├── progress.md    part, status, attempt, last_score, last_date
├── LOG.md         one line per finished quiz
└── parts/03-functions/
    ├── lesson.md              page range, key questions, terms to watch
    ├── quiz-2026-12-19-1.md   "Score: 65% · FAIL", then each question, your answer, the right answer, why
    ├── weak-points.md         what you missed
    └── reteach-2026-12-20.md  what Claude taught again before the next try
```

### How a session works

The full rules are the task prompts, `goal.PlanPrompt` and `goal.Prompt` in `internal/goal/goal.go`. In short:

1. **Plan.** Making a goal also makes a second task, `Plan · <book>` (kind `plan`, no schedule), shown on the Tasks tab. It reads the table of contents and your instructions, and proposes parts of 15 to 30 pages. You ask for changes until you reply `approve`; only then does it write `PLAN.md` and `progress.md`. As soon as `PLAN.md` exists, orch marks the plan task done. Its messages go to a thread in the goal's Discord channel. On the Goals tab, `r` starts the plan task while the plan is not done, and the goal's sessions after that. A goal session that finds no `PLAN.md` only says so and stops. Goals made before this change plan inside their first session.

   One session at a time: a goal or plan task never starts a new session while one of its sessions works or waits for you. A plan session that shows you the plan and waits for `approve` counts too. `r` then says so; answer that session with `a`, or stop it with `x` and press `r` again. The scheduler skips such a run, and also a goal run while its plan task is not done. A skip is written to the runs file and sent as a notice; it never turns the schedule off. A plan task cannot run again after `PLAN.md` exists: send `replan` in a goal session instead.
2. **Every later session.** Claude reads `progress.md`. After a pass, a new part opens only when the "New part every" days have gone by. After a fail, the session re-teaches the weak points and gives a new quiz.
3. **Lesson.** Claude writes `lesson.md` with the page range and key questions, not a summary. You read the pages, then reply `ready`.
4. **Quiz.** 20 questions in batches of 5. During the quiz there are no grades or hints. After the last answer, Claude grades all answers in one pass and shows the score, PASS or FAIL, and what you missed. It writes the quiz file, `LOG.md` and the status. That result is final. The next session only reads the status.
5. **Fail.** Claude writes `weak-points.md`. Reply `retry` to re-learn and take a new quiz now, or wait for the next session. Old questions are never reused.

Commands at any time: `retry`, `replan`, `regrade <n>`.

When a goal session ends, the notification shows the newest `LOG.md` line, for example `Clean Code: 2026-12-19 · 03 · attempt 2 · 85% · PASS`.

Claude grades the answers. The quiz file shows every grade with its reason, so you can check it and send `regrade <n>`.

## 2. Discord

### Set it up

1. In the Discord Developer Portal, make an application and add a bot. Copy its token.
2. Turn on "Message Content Intent" on the Bot page. Sending works without it. Without it, your messages reach orch with no text, and orch tells you so in the channel.
3. Invite the bot to your private server with these permissions: View Channel, Send Messages, Create Public Threads, Send Messages in Threads, Read Message History, and Manage Channels (to make the project and goal channels).
4. Turn on Developer Mode in Discord (Settings, Advanced). Then right-click a channel, your name or your server icon and choose "Copy ID".
5. Save the token and add the config below:

   ```sh
   printf '%s\n' 'YOUR-TOKEN' > ~/.config/orch/discord-token
   chmod 600 ~/.config/orch/discord-token
   ```

6. Run `orch discord test`. It sends one message to each channel and says which ones fail.
7. Restart the scheduler. Only `orch daemon` posts, so the TUI and the CLI never post twice.

### Rules

1. Where news goes:

   | Task | Channel | Threads |
   |---|---|---|
   | Goal | its own channel, named after the book, like `clean-code` | one per session, like `Run 3 · Sat 19 Dec` |
   | Task of a project | `discord_channel` of the project, or else its own channel, named after the project | one per task |
   | Task with no project | `default_channel` | one per task |

   orch makes the missing channels on the first message, only when `guild_id` is set. Without it, goals and projects with no `discord_channel` use `default_channel`. A made channel you delete is made again on the next message.
2. A thread is named like `T12 · Clean Code`. The thread ids are kept in `~/.local/share/orch/discord.json`, not in the task file, so the scheduler never rewrites a task you may be editing. A thread you delete is made again on the next message. A task that moves to another channel gets a new thread.
3. Every bot message starts with a tag like `[T12 run 5]`.
4. The bot posts when a run starts, needs you, is done, or failed, and when a scheduled run waits or is skipped. "Needs you" and "is ready" also carry Claude's last reply, so you see the quiz questions in the thread. For a finished task (not a goal), "is ready" carries only its report: Summary, Corner cases and Heads up (see the user manual, 9e2), with `##` headings. A session that already needs you when the scheduler starts is posted too, once: `discord.json` keeps a hash of the last message per task, so a restart does not post it again. Text over Discord's 2000-character limit is never cut: it goes as several messages, in order. The split happens at `#` headings first, then at blank lines, then at lines; a code block that is split is closed and opened again, and tables are sent as code blocks because Discord does not draw them. A 429 answer waits `retry_after` and tries again. Goal sessions get one more system-prompt line: format replies as Markdown with `##` headings and lists, no tables. Messages never ping anyone.
5. In a goal session's thread, plain text continues that session. In a goal's channel itself, and in a task thread, plain text continues the task's last session (a quiz answer, `ok`, `ready`, `retry`). If that session is still working, the message is not sent and the bot says so. Text that starts with `!` is a command: `!run`, `!stop`, `!status`, `!logs` (the last 25 lines), `!retry` (the same as sending `retry`), `!help`.
6. `default_channel` is also the main channel. There and in project channels (set or made): `!tasks` (not done), `!tasks done`, `!tasks all`, `!running` (working or needs you), `!run T12`, `!stop T12`, `!status T12` (the last 5 runs), `!logs T12`, `!new <words>`, `!help`. A project channel lists only its own tasks. Other text in a channel is ignored.
7. `!new` makes one `claude -p` call with `optimizer_model`, no tools and no saved session, so every draft starts empty. Claude gets the projects with their repos (name and folder) and their default model and effort, the `models` list and the effort levels. It picks the project, the repos the work needs, the lead repo, the schedule, the prompt, and a model or effort only when the request needs another one. In a project channel, the draft always uses that project. orch checks every value against `config.yaml`: a repo, model or effort that does not exist is dropped and the project's default is used; when Claude picks no repo of a multi-repo project, every repo is in and a note says so. Permission comes from the project. The bot then shows the whole task as it will be saved: title, project, repos with the lead first, model, effort, permission, schedule and prompt. Nothing is saved until you reply `!yes` in the same channel; `!no` drops it. A draft can never use `bypassPermissions`. Drafts are kept in memory, so a scheduler restart drops them.

### Config

```yaml
discord:
  token_file: ~/.config/orch/discord-token   # chmod 600
  user_id: "1234567890"                      # only this user's messages are read
  default_channel: "111..."
  guild_id: "333..."                         # your server; orch makes project and goal channels here
projects:
  shop:
    discord_channel: "222..."
```

### How it works

- Sending uses the HTTP API: `POST /channels/{id}/messages`. It needs only Go's standard library. Channels are made with `POST /guilds/{id}/channels`; their ids are kept in `discord.json`.
- Replies are read by polling `GET /channels/{id}/messages?after=<last id>` every 5 seconds, for `default_channel`, the project and goal channels, and the threads of tasks that ran in the last 7 days. A goal session's thread is read for 7 days after it was made. The last message id read per channel is kept in `discord.json`. The first read of a channel only marks where reading starts, so old messages are never acted on.
- `config.yaml` is read again on every poll, so a new project channel counts at once.
- It all runs inside `orch daemon`.
- The bot needs "Message Content Intent" turned on in the Developer Portal, or Discord sends empty message text. It needs these permissions: View Channel, Send Messages, Create Public Threads, Send Messages in Threads, Read Message History.

### Security

Text that the bot accepts becomes a prompt for Claude on your machine. So the bot ignores every message that is not from `user_id`, ignores bots, and can never change a task's permission mode.

## 3. Decisions

- **No SQLite.** Notes and quizzes must be Markdown, so Markdown is the source of truth. Add SQLite later only as an index for reports across goals.
- **Polling, not the Gateway.** A 5-second delay is fine, and polling needs no websocket dependency.

## 4. Order of work

1. Book goals, and removing the vault code. Done.
2. Discord sending: channels, threads, tags. Done.
3. Discord replies, the channel commands, and `!new`. Done.
