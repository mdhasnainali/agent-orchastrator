// Package keys is the one table of actions. Key handling, footer, help and palette all read it.
package keys

import "charm.land/bubbles/v2/key"

type Action struct {
	ID      string
	Name    string // shown in the palette
	Binding key.Binding
}

func a(id, name, help string, keys ...string) Action {
	return Action{id, name, key.NewBinding(key.WithKeys(keys...), key.WithHelp(keys[0], help))}
}

// ah is like a, with the key text shown in the footer set by hand (for keys that come in pairs).
func ah(id, name, helpKey, help string, keys ...string) Action {
	return Action{id, name, key.NewBinding(key.WithKeys(keys...), key.WithHelp(helpKey, help))}
}

// All is every action. Order is the order in `?` and the palette.
var All = []Action{
	a("up", "Move up", "up", "up", "k"),
	a("down", "Move down", "down", "down", "j"),
	a("enter", "Open", "open", "enter"),
	a("attach", "Attach (ctrl+] comes back)", "attach", "a"),
	a("right", "Open sessions", "sessions", "right", "l"),
	a("left", "Back", "back", "left", "h"),
	a("back", "Go back", "back", "esc"),
	a("watch", "Watch live output", "watch", "w"),
	a("run", "Run task now", "run", "r"),
	a("fork", "Run again as a fork", "fork", "f"),
	a("stop", "Stop session", "stop", "x"),
	a("new", "New task", "new", "n"),
	a("edit", "Edit task", "edit", "e"),
	a("done", "Mark done, or not done", "done", "d"),
	a("todo", "Move task back to To do", "to do", "t"),
	a("delete", "Delete task", "delete", "D"),
	a("tweak", "Tweak: new prompt for a run", "tweak", "c"),
	a("prompts", "Show all prompt versions", "prompts", "P"),
	a("scope", "Cycle scope", "scope", "s"),
	a("filter", "Filter", "filter", "/"),
	a("focus", "Switch pane focus", "pane", "tab"),
	a("follow", "Watch: toggle follow", "follow", "f"),
	a("help", "Show help", "help", "?"),
	a("palette", "Command palette", "commands", "ctrl+p"),
	a("tab1", "Go to Home", "Home", "1"),
	a("tab2", "Go to Projects", "Projects", "2"),
	a("tab3", "Go to Tasks", "Tasks", "3"),
	a("tab4", "Go to Calendar", "Calendar", "4"),
	a("tab5", "Go to Goals", "Goals", "5"),
	a("prev", "Previous tab", "prev tab", "["),
	a("next", "Next tab", "next tab", "]"),
	ah("cal-move", "Calendar: move between days", "←↑↓→", "move", "left", "right", "up", "down", "h", "j", "k", "l"),
	ah("month", "Calendar: change month", ",/.", "month", ",", ".", "pgup", "pgdown"),
	a("today", "Calendar: jump to today", "today", "t"),
	a("view", "Switch view", "view", "v"),
	a("project", "Edit this project", "edit project", "p"),
	a("day-tasks", "Calendar: tasks of the day", "day tasks", "o"),
	a("pause", "Goals: pause or resume", "pause", "p"),
	a("rules", "Goals: edit GOAL.md", "rules", "g"),
	a("notes", "Read reports, heads-up, notes", "notes", "o"),
	a("banner", "Demo: scheduler banner", "banner", "b"),
	a("quit", "Quit", "quit", "q"),
}

// Get finds an action by id.
func Get(id string) Action {
	for _, x := range All {
		if x.ID == id {
			return x
		}
	}
	panic("unknown action " + id)
}

// Footer is the 3 to 5 most useful action ids for each context.
var Footer = map[string][]string{
	"home":     {"enter:open", "attach", "watch", "run", "view:board", "help"},
	"board":    {"enter:open", "tweak", "todo", "done", "view:list"},
	"prompts":  {"up:scroll", "back"},
	"tasks":    {"enter:details", "attach", "watch", "run", "new", "help"},
	"sessions": {"attach", "watch", "fork", "stop", "focus"},
	"narrow":   {"enter:details", "right", "run", "new", "help"},
	"detail":   {"up:pick session", "attach", "notes:report", "tweak", "prompts", "stop", "run", "back"},
	"watch":    {"attach:attach and answer", "follow", "up:scroll", "back"},
	"calendar": {"cal-move", "enter:day tasks", "today", "view", "new"},
	"projects": {"up:move", "enter:open", "new:new project", "edit", "stop:delete"},
	"goals":    {"notes", "enter:open", "attach:answer", "run", "new:new goal", "pause", "help"},
	"notes":    {"up:pick a file", "enter:read", "back"},
	"note":     {"up:scroll", "back:files"},
	"project":  {"back:all projects", "enter:details", "attach", "run", "new:new task", "project", "help"},
	"agenda":   {"up:move", "enter:open task", "day-tasks", "view:month view", "new"},
	"empty":    {"new", "help", "quit"},
	"help":     {"up:scroll", "back:close"},
	"palette":  {"up:move", "enter:run", "back:close"},
	"filter":   {"enter:keep the filter", "back:clear it"},
	"other":    {"back", "quit"},
}
