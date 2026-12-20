<div align="center">

<h1>orch</h1>

<p><b>A task manager for Claude Code background sessions.</b><br>
Write a prompt once. Run it now or on a schedule. Watch, attach to and review every session from one terminal app.</p>

<p>
<a href="https://github.com/mdhasnainali/agent-orchastrator/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/mdhasnainali/agent-orchastrator?sort=semver&color=7aa2f7"></a>
<a href="https://github.com/mdhasnainali/agent-orchastrator/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/mdhasnainali/agent-orchastrator/actions/workflows/ci.yml/badge.svg"></a>
<img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/mdhasnainali/agent-orchastrator?color=9ece6a">
<img alt="Platforms" src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS-bb9af7">
<img alt="No API key" src="https://img.shields.io/badge/API%20key-not%20needed-e0af68">
</p>

<p>
<a href="#install">Install</a> ·
<a href="#quick-start">Quick start</a> ·
<a href="#update">Update</a> ·
<a href="docs/07-user-manual.md">User manual</a> ·
<a href="#how-it-works">How it works</a>
</p>

<img src="docs/images/home.png" alt="The orch Home board: tasks in To do, Working, Review and Done columns" width="900">

</div>

---

## Why orch

Claude Code can run sessions in the background (`claude --bg`). When you run many of them, it is hard to keep track. Which one waits for your answer? Which one failed last night? Which prompt did you send?

`orch` keeps that list for you. A **task** is a saved prompt with a model, an effort level and a folder. Each time a task runs, Claude Code starts a new background session. `orch` shows all sessions of all tasks on one board, and you open any of them with one key.

`orch` uses your own Claude login. It needs no API key, and it stores no chat text. Claude Code keeps the chats.

## Features

<table>
<tr>
<td width="50%" valign="top">

### 📋 Tasks, not loose sessions
Save a prompt with its model, effort, permission mode and allowed tools. Run it again any time. Every run is listed under its task.

### 🗂️ A board for review
Four columns: To do, Working, Review, Done. A finished run waits in Review until you accept it, tweak it, or send it back.

### 👀 Watch or attach
See live output without attaching. Press `a` to take over the session, and `ctrl+]` to come back.

</td>
<td width="50%" valign="top">

### ⏰ Schedules
Run a task once at a set time, or repeat it with a cron line. A small daemon starts due runs, even when the app is closed.

### 🔁 Tweak and fork
Send a follow-up prompt to the same session, start a fresh one, or fork it. Every prompt version is kept.

### 🧩 Multi-repo projects
One task can start one session per repo. The sessions get each other's names, so they can work together.

</td>
</tr>
</table>

More: token and context use per session, a month calendar of planned runs, desktop notifications, a command palette (`ctrl+p`), and colors that follow your terminal theme.

## Screenshots

<table>
<tr>
<td align="center" width="50%"><img src="docs/images/form-filled.png" alt="The new task form"><br><b>New task form</b><br>The summary shows the exact <code>claude</code> command.</td>
<td align="center" width="50%"><img src="docs/images/task-page-tweaked.png" alt="A task page with its sessions"><br><b>Task page</b><br>Usage, prompt versions and every session.</td>
</tr>
<tr>
<td align="center"><img src="docs/images/watch.png" alt="Watching a session"><br><b>Watch</b><br>Live output of a session, full screen.</td>
<td align="center"><img src="docs/images/calendar.png" alt="Calendar month view"><br><b>Calendar</b><br>Planned, finished and failed runs by day.</td>
</tr>
<tr>
<td align="center"><img src="docs/images/projects.png" alt="Projects list"><br><b>Projects</b><br>What is busy in each project.</td>
<td align="center"><img src="docs/images/palette.png" alt="Command palette"><br><b>Command palette</b><br>Every action, one search away.</td>
</tr>
</table>

All screenshots come from `orch demo`, which shows the app with fake data.

## Install

You need **Linux or macOS** (amd64 or arm64), and [Claude Code](https://docs.claude.com/en/docs/claude-code) installed and logged in.

Run this one line:

```sh
curl -fsSL https://raw.githubusercontent.com/mdhasnainali/agent-orchastrator/main/install.sh | sh
```

The script downloads the right binary for your system from the [latest release](https://github.com/mdhasnainali/agent-orchastrator/releases/latest). It checks the SHA-256 checksum, then puts `orch` in `~/.local/bin`. It needs no `sudo` and no Go.

Then check your setup:

```sh
orch --version
orch doctor
```

<details>
<summary><b>Install options</b></summary>

Set these variables before `sh`:

| Variable | Default | Meaning |
|---|---|---|
| `ORCH_VERSION` | newest release | A release tag, for example `v0.2.0` |
| `ORCH_INSTALL_DIR` | `~/.local/bin` | The folder for the binary |

Example:

```sh
curl -fsSL https://raw.githubusercontent.com/mdhasnainali/agent-orchastrator/main/install.sh | ORCH_VERSION=v0.2.0 ORCH_INSTALL_DIR=/usr/local/bin sh
```

If the folder is not on your `PATH`, the script tells you the line to add to your shell file.

</details>

<details>
<summary><b>Build from source</b></summary>

You need Go (the version in `go.mod`).

```sh
git clone https://github.com/mdhasnainali/agent-orchastrator.git
cd agent-orchastrator
go build -o ~/.local/bin/orch ./cmd/orch
```

A source build reports its version as `dev` and never shows the update notice. `orch update` replaces it with the newest release.

</details>

## Update

`orch` checks for a new release at most once a day. When there is one, it prints one line after a command ends:

```
orch v0.3.0 is out (you have v0.2.0). Run: orch update
```

Update with one command:

```sh
orch update          # download the newest release and replace the binary
orch update --check  # only say if a newer version exists
```

`orch update` checks the SHA-256 checksum before it replaces anything. If the scheduler service runs, it restarts it, so the service uses the new version too. Running Claude sessions keep running. The install script does the same. A scheduler you started by hand with `orch daemon` must be restarted by you; `orch update` says so.

To turn off the daily check, set `ORCH_NO_UPDATE_CHECK=1`. The check never runs inside the scheduler service.

## Quick start

**1. Add a project.** A project is a name for a folder. Claude runs inside that folder. Create `~/.config/orch/config.yaml`:

```yaml
projects:
  myapp:
    path: ~/code/myapp
    model: sonnet
    effort: high
    permission: acceptEdits
```

Open `claude` once in that folder and accept the trust question. Without it, background sessions stop with `Workspace not trusted`.

**2. Create a task.**

```sh
orch task new
```

Write a title and a prompt. Pick the project, model and effort. Under **When**, choose **Run now**, then **Save**.

**3. Open the app.**

```sh
orch
```

Your task is on the board. Press `enter` to open its page, `w` to watch it, or `a` to attach. Press `?` for all keys.

**4. (Optional) Run tasks on a schedule.**

```sh
orch daemon install   # writes a systemd user service (Linux) or a LaunchAgent (macOS)
```

It prints the command that starts the service.

## Commands

| Command | What it does |
|---|---|
| `orch` | Open the full-screen app |
| `orch task new` / `orch task edit <id>` | Open the task form |
| `orch task ls` | List tasks |
| `orch task rm <id>` | Delete a task for good |
| `orch run <id>` | Run a task now |
| `orch sessions <id>` | List every session of a task |
| `orch logs <id> [run]` | Print recent output of a session |
| `orch open <id> [run]` | Attach to a session |
| `orch stop <id> [run]` | Stop a session |
| `orch ls` | List all Claude sessions on this machine, joined to tasks |
| `orch daemon install` / `status` / `uninstall` | Manage the scheduler service |
| `orch goal new <folder> --pdf <file>` | Make a book goal: one part per session, a quiz, the next part after a pass. Also the Goals tab (`5`) |
| `orch goal ls` / `pause <id>` / `resume <id>` | List goals with progress; stop or restart their sessions |
| `orch config init` | Write a starter `config.yaml` with the defaults and notes (never overwrites) |
| `orch discord test` | Send a test message to each Discord channel in the config |
| `orch template init` | Write two starter prompt templates |
| `orch doctor` | Check `claude`, login, config, projects and the scheduler |
| `orch update [--check]` | Update to the newest release |

The [user manual](docs/07-user-manual.md) explains every screen, key and setting.

## How it works

```mermaid
flowchart LR
    You -->|form or CLI| Orch[orch]
    Orch -->|saves| Files[(Task files<br>+ run lists)]
    Daemon[orch daemon] -->|reads| Files
    Orch -->|claude --bg| Claude[Claude Code<br>background sessions]
    Daemon -->|claude --bg| Claude
    Orch -->|claude agents --json<br>claude logs| Claude
```

- A task is one Markdown file in `~/.config/orch/tasks/`, next to `config.yaml`, so one folder holds projects, goals and tasks. The settings are at the top, the prompt is the body. You can edit it in any editor. Deleting removes the file, its runs and its sessions for good (`D` in the app, `orch task rm` in the terminal).
- Next to it, a `.runs.jsonl` file lists the session ids of each run. It holds ids, never chat text.
- `orch` starts every run as `claude --bg`, and reads the state from `claude agents --json` every 2 seconds.
- The daemon wakes every 30 seconds and starts due runs. Only one daemon runs at a time.

Design notes are in [`docs/`](docs/00-START-HERE.md).

## Safety

- `orch` removes `ANTHROPIC_API_KEY` from every `claude` it starts, so your subscription is used, not your API account.
- `orch` never reads your login token.
- `orch` never runs a shell. It starts `claude` with a plain argument list, so a prompt cannot run a command.
- The form hides `bypassPermissions` unless you turn on `allow_bypass_permissions` in the config.

> [!NOTE]
> Anthropic's usage limits assume ordinary personal use. `orch` limits live sessions to 3 by default (`max_live_sessions`). Do not use it to run many agents in parallel.

## Uninstall

```sh
orch daemon uninstall     # only if you installed the service; stop it first with the command it prints
rm ~/.local/bin/orch
```

Your tasks and settings stay in `~/.config/orch` and `~/.local/share/orch`. Delete those folders too if you want them gone. Your chats stay in Claude Code.

From a copy of this repo, `scripts/uninstall-local.sh` does the same in one step: it stops and removes the scheduler service and deletes the binary. Add `--purge` to also delete the config and data folders; it asks first. Goal folders, repos and Claude chats are never touched.

## Build and install from your own copy

To use your local changes without a release:

```sh
scripts/install-local.sh
```

It runs `go vet` and the tests, builds `orch` with a version like `v0.1.0-3-g7222400-dirty`, puts it in `~/.local/bin/orch`, and restarts the scheduler service if it runs. Run it again after every change. Until a newer release exists, `orch update` leaves this build alone.

## Release a new version

For maintainers. Push a tag that starts with `v`:

```sh
git tag v0.2.0
git push origin v0.2.0
```

The `release` workflow runs the tests, builds the binaries for Linux and macOS (amd64 and arm64), and publishes them with `checksums.txt`. The install script and `orch update` pick up the new release at once. To test the build on your machine, run `scripts/build-release.sh v0.2.0`. The files go to `dist/`.
