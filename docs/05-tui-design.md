# 05 — TUI design: look, feel and behavior

Status: final draft, waiting for your approval. Written 2026-12-13.
Platforms: macOS and Linux (Ubuntu, Omarchy). See `06-platforms.md`.

## 1. What the TUI must feel like

1. **Calm.** Few things on screen. One clear next action. Plain words, no jargon.
2. **Yours.** Colors come from your own system theme. If you change your Omarchy theme, `orch` changes too.
3. **Fast.** It never freezes. Every call to `claude` runs in the background.
4. **Discoverable.** You never have to remember a key. The bottom line shows the keys for what you are doing. `?` shows all of them. `ctrl+p` finds any action by name.
5. **Safe.** Anything that destroys something asks first, and says what will happen.
6. **Honest about progress.** You see what is running, what needs you, and what is done. No streaks and no shame.

## 2. What I studied, and what `orch` copies

I read the docs and configs of lazygit, k9s, Claude Squad, Claude Code's own agent view, GitHub's TUIKit design foundations, and Charm's v2 docs. I could not see screenshots, so the visual details come from documentation, not from pixels. The Crush README has no TUI details, so I do not cite it.

| Source | What it does | What `orch` copies |
|---|---|---|
| lazygit | Rounded borders. The focused panel gets a bold colored border. A bottom line shows key hints, and it also shows a loader while something runs. `?` opens a key menu. A list footer shows "5 of 20". Panels stack when the window is narrow (below 84 columns). Colors are ANSI names or hex, with dark and light variants. Nerd Font icons are off by default. It checks for outside changes every 2 seconds. | The same focus style, bottom line, list footer, narrow-window stacking, icons off by default, and 2 second refresh. |
| k9s | Skins are files with named colors for each screen region. A special `default` color keeps the terminal background. Resource states have their own colors. `:` opens a command line. | Semantic color names. We never paint the background. A command palette. |
| Claude Squad | A list on the left, a preview on the right. A menu at the bottom. `n` new, `N` new with a prompt, `D` kill, `enter` attach, `?` help. | Same ideas. We add task names, model and effort, and clear state words. |
| Claude Code agent view | Sessions grouped as Needs input, Working, Ready for review, Completed. Needs input is yellow. Failed is red. | The same groups and colors, so the screen feels familiar. |
| GitHub TUIKit | Use semantic color tokens, not fixed colors. Design for few colors, then add more. Never use color alone. Avoid the dim attribute. Respect `NO_COLOR`. Keep a footer of 3 to 5 keys. Offer ASCII fallbacks. Keep animation small. Idle at zero redraws. Errors must include the fix. Destructive confirmations are never the Enter default. | All of it. It is the base of sections 4 to 9. |
| Charm v2 docs | `View()` returns a `tea.View`. The renderer does color downsampling and synchronized output by itself. `help` and `key` give one table of keys for the help line and the key handling. Huh has `ThemeBase16`, which uses the terminal's own colors. | We build on these. |

## 3. Theme

### 3.1 The rule

`orch` has no fixed color scheme of its own. It reads your system theme, turns it into named roles ("tokens"), and uses only the roles. It never paints the whole screen background. Your terminal background, and any transparency you set, stay as they are.

### 3.2 The tokens

| Token | Used for | From Omarchy `colors.toml` | Fallback: terminal's 16 colors |
|---|---|---|---|
| `text` | Body text | `foreground` | default foreground |
| `textStrong` | Titles, the selected row | `bright_foreground` | default foreground, bold |
| `textMuted` | Hints, times, field labels | `dark_foreground`, lifted | bright black |
| `border` | Unfocused borders | `muted`, lifted | bright black |
| `borderFocus` | Focused border, active tab | `accent` | blue |
| `selection` | Background of the selected row | `selection` | reverse video |
| `surface` | Popups | `lighter_background` | default background |
| `working` | Working | `blue`, lifted | blue |
| `ok` | Ready, Done | `green`, lifted | green |
| `warn` | Needs you | `yellow`, lifted | yellow |
| `danger` | Failed, destructive actions | `red`, lifted | red |
| `info` | Scheduled, info messages | `cyan`, lifted | cyan |
| `secondary` | Learning items | `magenta`, lifted | magenta |

"Lifted" means: if the color is too faint on this theme, move it toward `foreground` in steps of 5% until it reaches the minimum contrast (section 3.4). This always works, because `foreground` is strong on every theme.

### 3.3 Where the tokens come from

`orch` tries these in order and uses the first that works.

1. **Your override file** `~/.config/orch/theme.yaml` (optional, later).
2. **Omarchy.** If `~/.local/state/omarchy/current/theme/colors.toml` exists, read it. The `mode` key says dark or light. This file exists on your machine now (theme: `tokyo-night`). It uses simple `key = "value"` lines, so a 15-line parser is enough. No TOML library is needed. Honor `$XDG_STATE_HOME`.
3. **The terminal's own colors.** Ask the terminal for its background and foreground (`tea.RequestBackgroundColor`, `tea.RequestForegroundColor`). Build `selection`, `surface` and `border` by mixing the two. Use the terminal's 16 colors for the status colors. If the terminal does not answer within 250 ms, assume a dark theme and use reverse video for the selected row.
4. **No color.** If `NO_COLOR` is set, use no color. Bold and the `▌` marker show the selection.

macOS Terminal.app and many Ubuntu terminals have no Omarchy file. They use step 3. Terminals with fewer than 16 million colors are handled by Bubble Tea, which reduces colors by itself.

### 3.4 Contrast: measured on all 24 Omarchy themes

I measured the WCAG contrast of every token against the background on every theme in `/usr/share/omarchy/themes` (19 dark, 5 light).

| Finding | Result | Rule |
|---|---|---|
| `foreground` on the background | At least 6.7:1 on all 24 | Safe for all body text. |
| `dark_foreground` | Below 4.5:1 on 20 of 24. Below 3:1 on 12 of 24 | Never use it raw for text. Lift it to 4.5:1. |
| `muted` | Below 3:1 on 19 of 24 (Tokyo Night: 1.9) | Lift borders to at least 2.5:1. |
| `red`, `yellow`, `green`, `cyan`, `accent` | Below 4.5:1 on up to 8 themes, mostly the light ones, and also miasma, solitude and nord | Lift when used as text. |
| `selection` against the background | Between 1.2:1 and 2.5:1 | Too faint alone. Add the `▌` marker and bold text. |
| `foreground` on `selection` | At least 4.9:1 on all 24 | Selected rows use `text` or `textStrong`. |
| `accent` on `selection` | Down to 2.5:1 | Never write text in `accent` on a selected row. |

Minimums: text 4.5:1, borders 2.5:1, status text 4.5:1. A unit test runs every theme through the lift function and checks these. The 24 `colors.toml` files are copied into `testdata/`, so the test also runs on macOS and in CI.

### 3.4a Live theme change (Omarchy only)

When you switch theme, Omarchy updates files under `~/.local/state/omarchy/current/`. One of them, `theme.generation`, changes. `orch` watches that folder (the folder, not one file, because the theme folder can be replaced). After a 100 ms delay it re-reads `colors.toml` and rebuilds all styles. No restart is needed. Your terminal updates its own 16 colors by itself.

### 3.5 Light themes

Five Omarchy themes are light (catppuccin-latte, flexoki-light, lupine, rose-pine, white). The `mode` key switches the lift direction and nothing else. The design test (section 12) must pass on `white` and `catppuccin-latte`.

## 4. Visual language

**Borders.** Rounded (`╭ ╮ ╰ ╯`) for panels and popups. One space of padding inside every border. The focused panel has a `borderFocus` border and a bold title. Others use `border`.

**Selection.** The selected row has a `▌` marker in `borderFocus`, a `selection` background, and bold `textStrong` text. If the pane is not focused, the marker stays and the background goes away.

**Text hierarchy.** Titles are bold `textStrong`. Body is `text`. Labels and hints are `textMuted`. No dim attribute (it looks different in each terminal), and no italics.

**Status shows three things at once: a symbol, a word and a color.** Never color alone.

| State | Word | Symbol | ASCII | Token | Claude's own state |
|---|---|---|---|---|---|
| Needs attention | Needs you | `▲` | `!` | `warn` | `blocked` |
| Running | Working | `●` (animated) | `*` | `working` | `working` |
| Finished a turn | Ready | `✓` | `+` | `ok` | `done` |
| Broke | Failed | `✗` | `x` | `danger` | `failed` |
| Ended | Stopped | `■` | `-` | `textMuted` | `stopped` |
| Has a schedule | Scheduled | `◆` | `@` | `info` | (task field) |
| Nothing running | To do | `○` | `o` | `textMuted` | (task field) |

The symbol in a task row is the live session's state. With no live session it is `◆` for a scheduled task, `○` for a task to do, and a muted `✓` for a done task. All symbols are common Unicode shapes with one cell of width. I avoided emoji and Nerd Font icons. `icons: unicode` is the default. `icons: ascii` uses the ASCII column. `icons: nerd` is optional (Omarchy has JetBrainsMono Nerd Font, but macOS and Ubuntu do not by default).

**Settings use Claude's own words.** The form and the detail pane show the real values, so you learn what `claude` receives. A short plain line under the focused field explains the choice.

| Setting | Shown as | Plain line |
|---|---|---|
| Model, Version | Two rows. Model is the family (Fable, Opus, Sonnet, Haiku, Default, Other…). Version is "latest" (the alias, for example `opus`) or a fixed version such as `5.5` (`claude-opus-5-5`). The line under the field shows the exact `--model` value. | An alias is always the newest model of that family and changes when a new version comes out. A fixed version never changes. |
| Effort | `low` `medium` `high` `xhigh` `max`, and Default | Higher thinks longer, is slower and uses more of your limit. |
| Permission | `Default`: passes nothing, so Claude Code uses its own settings. The Allowed tools rows are hidden. | Claude Code uses the permission mode and the allowed tools from its own settings. |
| `manual` | `manual` | Claude asks before it edits a file or runs a command. |
| `acceptEdits` | `acceptEdits` | Claude edits files without asking. It still asks before other actions. |
| `auto` | `auto` | Claude's auto mode decides which actions need a check. |
| `dontAsk` | `dontAsk` | Claude never asks. An action that needs approval is refused. Good for scheduled tasks, with allowed tools. |
| `plan` | `plan` | Claude only makes a plan. It does not change files. |
| `bypassPermissions` | `bypassPermissions` | No checks at all. Only for sandboxes. Hidden unless you enable it. |
| Allowed tools | Check boxes with the tool names: `Read` `Grep` `Glob` `Edit` `Write` `Bash(git *)` `WebFetch`, and a "More tools" line for any other name | Tools that run without asking. These are the names for `--allowedTools`. |
| Git worktree | Yes / No | Yes: a separate copy of the project on its own branch. You review and merge it. No: Claude works in the project folder. |

**Task status words:** To do, In progress, In review, Done.

**Layout details.** Labels are padded to the longest label in their group. Numbers are right-aligned. Lists never wrap. Long text ends with `…`. The detail pane wraps text. Indent by 2 columns per level.

## 5. Layout and size

```
 header   1 line    name · tabs · live count · daemon dot
 body     the rest  two panes (list + detail), or one pane
 footer   2 lines   line 1: keys for the focused pane. line 2: toast or status
```

| Terminal width | Layout |
|---|---|
| 100 columns or more | Two panes. List about 36 columns, detail takes the rest. |
| 60 to 99 | One pane. The list shows more columns. `→` or `l` opens the detail as a page. `←` or `esc` goes back. |
| Under 60 columns or 16 rows | One message: "Terminal too small. Need 60×16, now 52×14." Nothing else draws. |

Designed for 80×24. Comfortable at 100×30 and above.

Stable layout rules: the footer is pinned and never pushed off the screen. A fixed-width symbol column means a spinner never shifts text. Panels are never rearranged without your action. A modal never changes the size of the panels under it.

## 6. Keyboard

One table of key bindings (`key.Binding` from Bubbles) drives all four: the key handling, the footer line, the `?` overlay and the `ctrl+p` palette. They cannot drift apart.

**Layers.** The footer shows the 3 to 5 most useful keys for the focused pane. `?` shows everything. `ctrl+p` finds an action by typing part of its name, and shows its key.

| Layer | Keys | Shown |
|---|---|---|
| Always | `↑ ↓`, `enter`, `esc`, `q` | Footer |
| Common | `j k`, `g G`, `/` filter, `?` help, `ctrl+p` palette, `1`–`4` tabs, `[` `]` previous or next tab | Footer, then `?` |
| Actions | `n e r f x d w` (see `04-implementation-plan.md`, section 8) | Footer for the focused pane, all in `?` |

**Rules.**

- `esc` always goes back one level: close the overlay, leave the filter, leave the form.
- `ctrl+c` is never remapped. It cancels the current operation first, then quits.
- Both arrows and `j k` work. `enter` opens the chat. `→` or `l` moves into the detail pane (in the one-pane layout it opens the detail page).
- Only letters, arrows, `enter`, `esc`, `tab` and `ctrl+letter`. No Alt or Option combos (macOS Terminal sends special characters for them). No `shift+enter` or `ctrl+enter` (they need the Kitty keyboard protocol). No `ctrl+arrows` (macOS Mission Control). No `ctrl+b` (tmux). No `ctrl+s`, `ctrl+q` (flow control). No `ctrl+space` (input methods). No function keys.
- When a text field has focus, only the field's own keys work, plus `esc`, `tab`, `ctrl+e` (open editor) and `ctrl+o` (optimize prompt). The palette and the single-letter actions are off.
- Mouse is on by default: click to select, wheel to scroll. Nothing needs the mouse. Hold Shift to select text in most terminals. `mouse: false` turns it off.

## 7. Feedback

- **Show something within 100 ms.** Starting a session shows "● Starting T12…" in footer line 2 at once. The work runs in the background.
- **Success is short.** "Started T12 · sonnet · high". It clears after 3 seconds.
- **Errors say what happened and what to do.** `✗ Cannot read Claude sessions. Run orch doctor.` They stay until you press `esc`. They are never raw library text.
- **System problems use a banner** at the top of the body, for example when `claude agents --json` fails. It retries every 10 seconds. `esc` hides it.
- **Empty states have one action.** "No tasks yet. Press n to write your first task."
- **Confirm by severity.**

| Action | Confirmation |
|---|---|
| Mark done, change a setting | None. It can be undone. |
| Stop a live session | A popup. Default is No. It says: "Its chat stays in Claude, and you can open it again later." |
| Delete a task | A popup. Default is No. It says: "Deletes the task file. The chat stays in Claude." |
| A task with `bypassPermissions` | A popup that names the risk. |

A destructive popup is never confirmed by `enter` alone on the dangerous choice.

- **Notifications** use the operating system. They fire when a linked session becomes `blocked`, `done` or `failed`. See `06-platforms.md`.

## 8. Motion

- One spinner: `●∙∙`, `∙●∙`, `∙∙●`, `∙●∙`, every 180 ms. All frames have the same width.
- It runs only while at least one visible row is Working. When nothing moves, nothing redraws.
- State polling runs every 2 seconds while the Home or Tasks tab is visible, and every 10 seconds otherwise. The live preview refreshes every 2 seconds, for the selected row only.
- Over SSH (`SSH_TTY` or `SSH_CONNECTION` is set), the spinner is a static `●` and polling is every 5 seconds.
- `reduce_motion: true` also makes it static.
- Nothing else animates. The selection moves at once.

## 9. The prompt form

- One page inside the app, not three steps. Fields that do not apply are hidden: model name appears for "Other…", the date field for "Once", the time and day fields for "Repeat".
- Choices are drawn as radio buttons (`● medium  ○ high`) when they all fit on the line, and as `‹ high ›  3 of 6` when they do not. Allowed tools are check boxes (`[✓] Read  [ ] Edit`) ticked with `space`. Text fields are filled boxes (in `[ ]` without color). The prompt has a bar at its left edge.
- The label column is 14 wide. The focused field shows its label in the accent color and a one-line plain description under it. The description follows the chosen option, for example the permission words in section 4.
- Defaults come from the project. When you change the project, the model, effort and permissions that you did not touch follow the new project.
- A wide window (120 columns or more) shows a Summary panel: the task in plain words, the next run time, any problem, and the exact `claude` command.
- Save checks everything. On a problem the cursor jumps to the field and the bottom line says what to fix. It never opens a popup.
- `esc` and `ctrl+c` cancel. With unsaved changes, the first press asks "Discard this task?" and a second `esc` discards. The footer shows the keys of the focused field.
- `ctrl+e` opens your editor on the prompt (`editor` in config, then `$VISUAL`, then `$EDITOR`, then `vi`). `ctrl+o` asks Claude to improve the prompt and `ctrl+o` again gives your text back.
- Built on the Bubbles text area for the prompt and a small one-line editor for the other fields. Colors come from the theme tokens.

## 9b. The calendar

- Two views, switched with `v`: Month and List. The selected day is kept when you switch.
- **Month.** A grid of day tiles, Monday first. The tile background is a heat color: 1, 2, 3 or 4+ items give four steps from faint to strong. The steps are the theme background mixed with the accent, and each step keeps the text readable (checked for all 24 themes). Without a known background (terminal colors) the tiles have no heat color and the counts carry the meaning.
- Each tile shows the day number and counts with symbols, so color is never the only signal: `◆` planned runs, `○` vault tasks, `✓` runs that finished, `✗` runs that failed. Overdue vault tasks are red. On a tall window a tile also lists its first items. Today has a `●` after the number. The selected day has a frame.
- The wide layout has the grid on the left and a Day panel on the right. The narrow layout has the day list under the grid.
- **List.** Days in order, each with a heat tile, the date, "today", "in 3 days" and a summary line. Items show the time, a symbol, the title and how long until the run or how it ended. Days with nothing are skipped.
- Past days show what really ran (from the sessions). Planned runs from cron lines are only shown from now on.

## 10. Screens

Widths are real. These are drawings, not the final look. In the real UI, `[Home ▲1]` is a pill with a `borderFocus` background, and `▌` is colored. The text in the live preview is only an example. The real text comes from `claude logs`.

**Home, 96 columns.** The screen you see first.

```
 orch   [Home ▲1]  Tasks  Calendar  Learn                    1 needs you · 2 running · daemon ●
╭─ Home ───────────────────────────────────────────────╮╭─ Watching T12 · live output ─────────╮
│ NEEDS YOU · 1                                        ││ ▲ Needs you · permission prompt      │
│ ▌▲ T12 Fix flaky test         permission         12m ││ sonnet · high · previa-api           │
│                                                      ││ ──────────────────────────────────── │
│ RUNNING · 2                                          ││ Running test_retry_backoff 20x       │
│  ● T14 Add retry to client    working             4m ││ 19 passed, 1 failed                  │
│  ● T21 Weekly digest          working             1m ││                                      │
│                                                      ││ Claude wants to run:                 │
│ UPCOMING · 3                                         ││   pytest tests/test_retry.py -x      │
│  ◆ T20 Morning brief          in 14h       Mon 07:30 ││ Allow?  (waiting for you)            │
│  ◆ T22 Backup check           in 2d        Wed 02:00 ││                                      │
│  ◆ T20 Morning brief          in 2d 14h    Tue 07:30 ││ ⏎ attach and answer                  │
│                                                      ││                                      │
│ RECENT · 2                                           ││                                      │
│  ✓ T09 Rename config keys     ready               1h ││                                      │
│  ✗ T18 Lint sweep             failed              3h ││                                      │
╰──────────────────────────────────────────────────────╯╰──────────────────────────────────────╯
 ⏎ attach   w watch   x stop   r run   / filter   ? help                        ctrl+p commands
 Scheduler running · next run: T20 Morning brief in 14h
```

**Home, 80 columns (one pane).** `w` opens the full-screen watch view.

```
 orch   [Home ▲1]  Tasks  Calendar  Learn                  2 running · daemon ●
╭─ Home ───────────────────────────────────────────────────────────────────────╮
│ NEEDS YOU · 1                                                                │
│ ▌▲ T12 Fix flaky test        permission        12m                           │
│                                                                              │
│ RUNNING · 2                                                                  │
│  ● T14 Add retry to client   working            4m                           │
│  ● T21 Weekly digest         working            1m                           │
│                                                                              │
│ UPCOMING · 3                                                                 │
│  ◆ T20 Morning brief         in 14h      Mon 07:30                           │
│  ◆ T22 Backup check          in 2d       Wed 02:00                           │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⏎ attach   w watch   r run   / filter   ? help

```

**Home, when the scheduler is off.** This banner sits above the sections.

```
 ▲ Scheduler is not running. Scheduled tasks will not start.
   Run  orch daemon install  to start it at login.   [esc] dismiss
```

**Watch, full screen.** Live output of one session. `enter` attaches.

```
 orch   [Home ▲1]  Tasks  Calendar  Learn                                  watching T12 · run 3
╭─ Watching T12 · Fix flaky test · run 3 · follow on ──────────────────────────────────────────╮
│ ▲ Needs you · permission prompt · sonnet · high · previa-api                                 │
│ ──────────────────────────────────────────────────────────────────────────────────────────── │
│ Running pytest tests/test_retry.py -k backoff, 20 runs                                       │
│ run 17/20 ... ok                                                                             │
│ run 18/20 ... ok                                                                             │
│ run 19/20 ... FAILED  assert delay == 4 (got 3)                                              │
│ Found it: the backoff uses integer division.                                                 │
│                                                                                              │
│ Claude wants to run:                                                                         │
│   python -m pytest tests/test_retry.py -x                                                    │
│ Allow?  (waiting for you)                                                                    │
╰──────────────────────────────────────────────────────────────────────────────────────────────╯
 ⏎ attach and answer   f follow   ↑ ↓ scroll   esc back

```

**Tasks, 96 columns.** One task with three sessions. All are listed, and each can be attached, watched or forked.

```
 orch   Home  [Tasks]  Calendar  Learn                                     2 running · daemon ●
╭─ Tasks · 5 ────────────────────╮╭─ T12 · Fix flaky test ─────────────────────────────────────╮
│ ▌▲ T12 Fix flaky test       ×3 ││ ▲ Needs you · permission prompt · 12m                      │
│  ● T14 Add retry to client  ×1 ││                                                            │
│  ✓ T09 Rename config keys   ×2 ││ PROJECT   previa-api          MODEL    claude-sonnet-5-5   │
│  ◆ T20 Morning brief        ×9 ││ PERMISSION acceptEdits        EFFORT   high                │
│  ◆ T22 Backup check         ×4 ││ SCHEDULE  none                NEXT RUN —                   │
│                                ││                                                            │
│                                ││ PROMPT                                                     │
│                                ││ ╭────────────────────────────────────────────────────────╮ │
│                                ││ │ The test `test_retry_backoff` fails about one run in   │ │
│                                ││ │ ten. Find the cause. Fix it. Run the test 20 times…    │ │
│                                ││ ╰────────────────────────────────────────────────────────╯ │
│                                ││                                                            │
│                                ││ SESSIONS · 3                   ⏎ attach · w watch · f fork │
│                                ││ ▌▲ r3  Today 14:32      manual     Needs you   3b1c…       │
│ All · Scheduled · Done  5 tasks││  ✓ r2  Yesterday 07:30  manual     Ready       60ed…       │
│                                ││  ✗ r1  Dec 11 07:30     manual     Failed      9a77…       │
╰────────────────────────────────╯╰────────────────────────────────────────────────────────────╯
 ⏎ attach   w watch   r run   n new   e edit   f fork   ? help                  ctrl+p commands

```

**Tasks, 80 columns (one pane).** `→` opens the sessions of the selected task.

```
 orch   Home  [Tasks]  Calendar  Learn                                2 running
╭─ Tasks · 4 · All ────────────────────────────────────────────────────────────╮
│ ▌▲ T12 Fix flaky test              previa-api    ×3                          │
│  ● T14 Add retry to client         previa-api    ×1                          │
│  ✓ T09 Rename config keys          infra         ×2                          │
│  ◆ T20 Morning brief               vault         ×9                          │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⏎ attach   → sessions   r run   n new   / filter   ? help

```

**Empty state**

```
 orch   Home  [Tasks]  Calendar  Learn                                0 running
╭─ Tasks ──────────────────────────────────────────────────────────────────────╮
│                                                                              │
│                                                                              │
│                                                                              │
│                                No tasks yet.                                 │
│                                                                              │
│                     Press  n  to write your first task.                      │
│         A task is a prompt that Claude can run now or on a schedule.         │
╰──────────────────────────────────────────────────────────────────────────────╯
 n new task   ? help   q quit

```

**New task (the "How it runs" part)**

```
╭─ New task ───────────────────────────────────────────────────────────────╮
│ ── How it runs ───────────────────────────────────────────────────────── │
│ ▌Project        ● previa-api  ○ infra  ○ vault                           │
│                 ~/work/previa-api                                        │
│  Model          ○ Default  ○ Fable  ○ Opus  ● Sonnet  ○ Haiku  ○ Other…  │
│  Version        ● latest  ○ 5.5                                          │
│  Effort         ○ Default  ○ low  ○ medium  ● high  ○ xhigh  ○ max       │
│  Permission     ○ Default  ○ manual  ● acceptEdits  ○ auto  ○ dontAsk  ○ plan │
│  Allowed tools  [✓] Read  [✓] Grep  [✓] Glob  [ ] Edit  [ ] Write        │
│                 [ ] Bash(git *)  [ ] WebFetch                            │
│  More tools     Bash(npm test), …                                        │
│  Git worktree   ● Yes  ○ No                                              │
│                 Claude makes a git worktree for this task: its own copy  │
│                 of the project, on its own branch. Your files stay       │
│                 untouched. When it is done, review and merge the branch. │
╰──────────────────────────────────────────────────────────────────────────╯
 tab next field   ←→ change   esc cancel
```

**Command palette, and a confirmation**

```
╭─ Commands ───────────────────────────────────────────────╮
│ > run                                                    │
│ ──────────────────────────────────────────────────────── │
│ ▌Run task now                                      r     │
│  Run again as a fork                               f     │
│  Run task by id…                                         │
│  Stop live session                                 x     │
│                                                          │
│ 3 of 24 commands                                         │
╰──────────────────────────────────────────────────────────╯
```

```
╭─ Stop session ───────────────────────────────────────╮
│                                                      │
│  Stop T12 · Fix flaky test?                          │
│  The session stops. Its chat stays in Claude,        │
│  and you can open it again later.                    │
│                                                      │
│      [ No ]     Yes, stop it                         │
╰──────────────────────────────────────────────────────╯
```

**System error banner**

```
 ✗ Cannot read Claude sessions: `claude agents --json` failed (exit 1).
   Run  orch doctor  to check your Claude Code install.   [esc] dismiss
```

## 11. Code structure for the TUI

```
internal/tui/
├── theme/        tokens.go, omarchy.go (colors.toml parser + watcher), terminal.go (derive), contrast.go (lift)
├── keys/         bindings.go          one table: handling, footer, help, palette
├── ui/           badge.go, footer.go, toast.go, modal.go, pane.go     small reusable pieces
└── screens/      home.go, tasks.go, watch.go, form.go, calendar.go, learn.go
```

Rules: no screen uses a color or a symbol directly. It asks the theme for a token and the badge for a state. All sizes come from the window size message. Every `claude` call goes through a `tea.Cmd`.

## 12. Tests for the design

- **Contrast test.** All 24 themes through the lift function. All minimums in section 3.4 must hold.
- **Golden render tests.** Render each screen to a string with fake data at 60×16, 80×24, 100×30 and 140×40, remove the color codes, and compare to saved files. Rendering a string is the same on macOS and Linux, so this runs in CI on both.
- **Mode tests.** The same screens with `icons: ascii`, with `NO_COLOR=1`, and with a light theme.
- **No raw colors.** A test greps `internal/tui/screens` for `lipgloss.Color(` and fails if it finds one.

## 13. Milestone M0b — look and feel prototype

Before any real logic, build the screens with fake data. It takes about a day. You see the real look in your own terminal and say what to change. This costs much less than changing it after the wiring exists.

Build: the theme package, the key table, the badge, footer, toast and modal, and the screens in section 10. The data is fake. The command is `orch demo`. It is hidden from the help.

You review it in these cases, and every one must look right:

- [ ] Ghostty on Omarchy, Tokyo Night.
- [ ] On Home, select a row in each section. The preview changes. `w` opens Watch. `esc` returns.
- [ ] Switch Omarchy to a light theme (`white`), and then to `catppuccin-latte`. The TUI follows without restart.
- [ ] A 80×24 window, and then drag it to 60×16 and smaller.
- [ ] `NO_COLOR=1 orch demo`. It is still usable.
- [ ] `ORCH_ICONS=ascii orch demo`.
- [ ] Over SSH: the spinner is still.
- [ ] macOS Terminal.app and iTerm2, if you have a Mac.
- [ ] Press `?`, `ctrl+p`, `n`, then `esc` from each. Nothing gets stuck.

## 14. Things I did not verify

- **Popups over the screen.** Lip Gloss v2 may have a layer or compositor for drawing a popup over other content. I did not confirm it. If it is missing, a popup replaces the screen content with the popup centered. It looks nearly the same.
- **Terminal behavior on macOS and Ubuntu.** I have only your Ghostty on Omarchy. The terminal claims in `06-platforms.md` come from general knowledge. The M0b checklist tests them.
- **ANSI palette contrast.** In fallback mode the 16 colors belong to your terminal theme. `orch` cannot lift them. Most themes are fine, but a bad theme can have low-contrast colors.
