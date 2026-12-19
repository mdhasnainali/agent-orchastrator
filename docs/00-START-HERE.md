# 00 — Start here

Working name: `orch`. Status: final draft, waiting for your approval. Written 2026-12-13.

`orch` is a terminal app for Linux and macOS. It manages tasks for Claude Code: you write a prompt, pick a model and effort, run it now or on a schedule, and watch or attach to every session. It uses your own Claude subscription. It needs no API key. It stores no chat.

## 1. Your requirements, checked

| You asked for | Where it is in the plan | Built in |
|---|---|---|
| A dashboard in the TUI | **Home** tab: Needs you, Running, Upcoming, Recent | Look in M0b, real data in M2 |
| Scheduled tasks | Schedule field in the form. Tasks tab scope "Scheduled". The scheduler starts them. | Form M1, scheduler M3 |
| Upcoming tasks | Home, **Upcoming**: the next 8 runs with "in 14h" and the time | M2 |
| Tasks that run now ("currently watching") | Home, **Running** and **Needs you**, with a live preview. `w` opens a full-screen watch view. | M2 |
| See any task | **Tasks** tab. CLI: `orch task ls`. | M1, M2 |
| Attach to any session and see what is happening | `enter` attaches. The preview and `w` show live output without attaching. CLI: `orch open`, `orch logs`. | M1, M2 |
| One task with many sessions, all listed | The task's **Sessions** list: run number, time, trigger, state. CLI: `orch sessions T12`. Each one can be attached, watched or forked. | M1, M2 |
| No stored chat | `orch` stores only the task and a list of session ids. Claude keeps the chat. | M1 |
| A form for prompt, model and effort | One-page form with a summary and a command preview | M1 |
| Beautiful and friendly TUI | `05-tui-design.md`: follows your system theme, plain words, symbol plus word plus color | M0b |
| macOS and Linux | `06-platforms.md` | All |
| Subscription only | `01-architecture.md`, section 5 | All |

## 2. Gaps I found and fixed

1. **No single screen showed running and upcoming work together.** Added the Home dashboard. The calendar was too late (M4), so Upcoming now ships in M2 and the calendar only adds a week grid.
2. **You could not see what a session does without attaching.** Added the live preview and the Watch view, using `claude logs`.
3. **Scheduled runs as one-shot `claude -p` could not be attached.** Now every task runs as a background session (`claude --bg`). This also removed the stream reader, the cost and rate-limit parsers, and a risk: Anthropic says `-p` may start ignoring your subscription login.
4. **A scheduled task could wait for a permission answer forever.** Scheduled tasks default to `dontAsk` plus an allow list, and the form offers presets.
5. **Restarting the service could kill running sessions.** The service files now say "kill only the main process". It needs a test (M0 check 10).
6. **An untrusted folder makes `claude --bg` fail.** `orch doctor` checks it, and the error shows the fix.
7. **Old scheduled sessions would pile up.** The daemon removes them from Claude's list after 7 days. The chats stay.
8. **Two notifications for one event.** Only the daemon notifies. The TUI notifies only if the daemon is off.

## 3. What I simplified

- Four tabs, not five: Home replaced Live.
- The `mode` field is gone. Permissions and allowed tools say it all.
- The runs file only has start lines. State comes from Claude.
- One way to run a task, not two.

## 4. The documents

| File | Read it for |
|---|---|
| `01-architecture.md` | How it works, what is stored, the subscription rules, the flows |
| `02-tech-stack.md` | Why Go, the library list with versions |
| `03-workflows.md` | Your daily coding, personal task and learning workflows (vault and Learn parts are replaced by `08-goals-and-discord.md`) |
| `08-goals-and-discord.md` | Book goals with quizzes, and the Discord bot plan |
| `04-implementation-plan.md` | **The spec**: file formats, commands, screens, keys, milestones |
| `05-tui-design.md` | Theme, symbols, layout, keys, feedback, screen drawings |
| `06-platforms.md` | macOS and Linux differences, services, terminals |

## 5. Milestones

| Milestone | Result | Time |
|---|---|---|
| M0 | A spike by hand: test the `claude` commands the plan depends on | One evening |
| M0b | `orch demo`: the real look with fake data. You approve it. | About one day |
| M1 | Task files, the form, `orch run / sessions / open / logs / ls / stop / doctor` | One weekend |
| M2 | The TUI: Home, Tasks, Watch, notifications, optimize prompt | One weekend |
| M3 | The scheduler daemon, cleanup, service install | One weekend |
| M4 | Calendar week grid, vault tasks, learning cards | Two weekends |

## 6. Not checked yet

- Whether `--model`, `--effort`, `--fork-session` and `--settings` work together with `--bg`. M0 checks 1 to 5.
- What `claude logs` prints, and whether it works for finished sessions. M0 check 8.
- Whether a restarted service keeps the sessions alive. M0 check 10.
- Anything at run time on macOS and Ubuntu. I only have your Omarchy machine. The code compiles for all four targets.
- Drawing a popup over other content.

## 7. Three small open items

1. Vault writes stay off until you turn them on. Is that right?
2. "Harder core" in your first message: did you mean `hcom`? It is optional and comes late (M5).
3. `orch` is a working name. Do you want another one?

## 8. How to start

Say: **"Implement M0b from docs/04-implementation-plan.md."** I build only that milestone, run its checks, and stop.
