package config

import (
	"errors"
	"os"
	"path/filepath"
)

// Init writes the starter config.yaml when there is none. It never overwrites a file; made says if it wrote one.
func Init() (made bool, err error) {
	if _, err := os.Stat(Path()); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(Path(), []byte(Starter), 0o644)
}

// Starter is the first config.yaml: the defaults, with a short note on each setting.
// A line starting with # is off; remove the # to use it. TestStarterMatchesDefaults keeps it in step with defaults().
const Starter = `# orch settings. Every setting is optional: a missing one uses the default shown here.
# Full list: docs/07-user-manual.md. Lines that start with # are off; remove the # to use them.

# orch's own sessions that may work at the same time. Ones waiting for you, and other Claude sessions, do not count.
max_live_sessions: 3

# Days to keep finished sessions of scheduled tasks in Claude's list. The chats stay. 0 turns this off.
cleanup_scheduled_after_days: 7

# Model that improves prompts (ctrl+o in the form) and drafts tasks for Discord's !new.
optimizer_model: sonnet

# Show bypassPermissions in the task form. Use it only in a sandbox.
allow_bypass_permissions: false

# Where task and goal files live.
# tasks_dir: ~/.config/orch/tasks

# Full path to claude. Empty: find it on PATH.
# claude_path: /usr/local/bin/claude

# Editor for ctrl+e in the form. Empty: $VISUAL, then $EDITOR, then vi.
# editor: nvim

# ascii draws the symbols with plain characters, for terminals without the fonts.
# icons: ascii

# A still spinner, for less motion on screen.
reduce_motion: false

# Models in the form. Leave this off to get orch's own list, which follows new releases.
# models: [fable, opus, sonnet, haiku]

# Projects: a name, and the repo folder. The Projects tab adds and edits them for you.
# projects:
#   shop:
#     path: ~/code/shop
#     model: sonnet
#     effort: medium
#     discord_channel: "222222222222222222"   # this project's task threads go here; empty: orch makes one (guild_id)

# Discord bot: a channel per project and per goal, a thread per task (per session for a goal), and commands.
# Setup: docs/08-goals-and-discord.md
# discord:
#   token_file: ~/.config/orch/discord-token   # chmod 600
#   user_id: "111111111111111111"               # only your messages are read
#   default_channel: "333333333333333333"       # main channel; tasks with no project
#   guild_id: "444444444444444444"              # your server: orch makes the project and goal channels here
`
