# 03 — My workflows

Status: draft, waiting for your approval. Written 2026-12-13.
This file says how you will use `orch` day to day. It covers coding, personal tasks and learning.

## 1. Principles

1. **The vault stays the source of truth for personal tasks and learning.** `orch` reads it. It writes only single lines, and only when you ask.
2. **`orch` links things. It does not copy them.** A task, a session and a track are joined by ids.
3. **Small rules, enforced softly.** `orch` warns. It does not block you.
4. **No streaks and no shame.** Your learning rules say progress is the total of wins. So `orch` shows counts of finished work, never "days missed".

## 2. Coding workflow

Start your day on **Home**. It shows what needs you, what is running, what is coming up and what just finished. Select a row to see its live output on the right.

1. **Write a task.** Press `n` (or run `orch task new`). Write the prompt. Choose the project, model, effort and permission mode. The task gets an id, for example `T12`.
2. **Run it.** Choose "Run now" in the form, or press `r` later. A background Claude session starts in its own git worktree. Its name is `T12-fix-flaky-test-r1` (`r1` means run 1).
3. **Do other things.** Home shows what is running and what needs you. A desktop notification tells you when a session is `blocked`, `done` or `failed`. Select its row to see the live output, or press `w` to watch it full screen.
4. **Step in when needed.** Press `enter` on the task or on one of its sessions. You are inside the real Claude session, with the full chat. Detach with `←` on an empty prompt or `Ctrl+Z`. The session keeps running.
5. **Review.** Open the chat and ask Claude for the diff and the test result, or check the branch yourself. For a second opinion, press `f` to start a fork that already knows the context.
6. **Finish.** Press `d`. The task and its prompt stay. The chat stays in Claude, and `enter` still opens it. Remove the worktree with `claude rm <id>` when the branch is pushed.

Rules for this workflow:

- At most 3 live sessions at the same time. This protects your subscription limits.
- A task can have many sessions. Every run starts a new one, and all of them are listed on the task. Each can be attached, watched or forked.
- Continue the same task on the next day with `start: resume`. Start a new task with `new`. Try a different idea with `fork`.
- Scheduled tasks never use `bypassPermissions`. They use `dontAsk` and a short allow list, so they never wait for you.

## 3. Personal task workflow

Your vault already has the system: daily notes, `#task` lines, dates with `📅`, and a rule of "max 3 personal items". `orch` plugs into it.

**What `orch` reads**

- Task lines in `00 Home/09 Journal/Daily Notes/YYYY-MM-DD.md`. The format is `- [ ] text #task 📅 2026-12-14`.
- Tasks with a due date inside `00 Home/08 Life Planning/Tracks/`.

**What `orch` can write, only when you ask**

- `orch task add --personal "call the bank" --due 2026-12-14` appends one line under `## 🎯 Plan` in today's note.
- `orch task done <id>` ticks one line and adds the `✅` date, in the Tasks plugin format.
- Every write changes one line, with a temp file and a rename. Obsidian picks up the change by itself.

**Morning brief (scheduled, 07:30 on weekdays)**

1. The daemon collects today's tasks, carried-over tasks and the tasks that are due soon.
2. It starts a background session in read-only mode (`dontAsk`, allowed tools `Read, Grep, Glob`) and asks for a short plan: at most 3 personal items, in order.
3. It shows the plan in the TUI and sends a notification.
4. It writes nothing to your vault. You choose what to copy.

**Soft rules `orch` shows as warnings**

- More than 3 personal items today.
- More than 2 active tracks. Your `Now.md` says: to add one, park one.

## 4. Learning workflow

Your learning rules say Claude is a tutor, not the one who understands for you. `orch` must keep that true.

**What `orch` reads**

- `Tracks/*.md`. The `track` and `next` fields tell it where you stopped. Example: `next: "Warm-up quiz on lesson 3, then lesson 4"`.
- The topic master page, to know the lesson list.

**How a learning session starts**

1. You press Enter on a learning card, for example "Learn Go · lesson 03".
2. `orch` starts a `bg` session with its working directory set to the vault. Claude then loads the vault `CLAUDE.md` and `.claude/rules/learning.md` by itself. `orch` adds no rules of its own.
3. The first prompt is the `next` text of the track. Claude must start with the warm-up quiz, as your rules say.
4. The session is linked to the track's task file (`kind: learn`, one file per track). The task's sessions list shows every session with its date. Enter opens the chat in Claude.

**What `orch` never does**

- It never writes your `✍️ My notes` or your quiz answers.
- It never ticks a lesson box for you. It reminds you to do it.
- It never shows streaks, overdue marks or "you missed" messages for learning.

**When you leave a track**

`orch` offers to resume the session and run your `/park` skill, so the Resume block and the `next` field are saved. Milestone M0 (the spike) checks that skills run this way.

**Optional reminders**

A schedule can start a learning session at a set time. The session asks the first quiz question and then waits. Its state is `blocked` or `done`, so it appears as "Needs input". It costs almost nothing until you answer. You open it when you have time.

## 5. Calendar

The calendar is a view. It joins three sources:

1. `orch` schedules: agent runs, with the next run time.
2. Vault tasks that have a date.
3. Learning reminders.

It has a day list and a week grid. Each schedule has a catch-up rule for when the machine was asleep. A `.ics` export is an optional later step.

## 6. Weekly review (Friday, scheduled)

1. `orch` collects from the task files and runs files: tasks done and sessions started this week, per project.
2. It collects from the vault: wins and ticked lesson boxes for the week.
3. It starts one read-only background session that writes a draft summary.
4. The draft appears in the TUI. You copy what you want into `Weekly Review`.

## 7. Defaults I will use unless you say no

| Setting | Default |
|---|---|
| Max live sessions | 3 |
| Scheduled task permission mode | `dontAsk` + allow list |
| Schedule turns itself off after | 2 failed runs in a row |
| Schedule catch-up | `skip` for reports, `run_once` for learning reminders |
| Vault writes | Off until you set `vault.write: true` in `config.yaml` |
| Notifications | System notification on `blocked`, `done`, `failed` (`notify-send` on Linux, `osascript` on macOS) |

## 8. Questions for you

Decided: Go and Bubble Tea. No database. No stored chat. A prompt form with model and effort choices.

Still open (the milestones are in `04-implementation-plan.md`, section 11):

1. **Vault writes.** Start read-only, and turn writes on later? This is my default.
2. **"Harder core".** Did you mean `hcom`? It is a later topic (M5).
3. **Name.** `orch` is a working name. Do you want another one?
