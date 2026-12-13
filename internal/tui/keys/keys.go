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
	a("enter", "Attach to session", "attach", "enter"),
	a("right", "Open sessions", "sessions", "right", "l"),
	a("left", "Back", "back", "left", "h"),
	a("back", "Go back", "back", "esc"),
	a("watch", "Watch live output", "watch", "w"),
	a("run", "Run task now", "run", "r"),
	a("fork", "Run again as a fork", "fork", "f"),
	a("stop", "Stop live session", "stop", "x"),
	a("new", "New task", "new", "n"),
	a("edit", "Edit task", "edit", "e"),
	a("done", "Mark task done", "done", "d"),
	a("scope", "Cycle scope", "scope", "s"),
	a("filter", "Filter", "filter", "/"),
	a("focus", "Switch pane focus", "pane", "tab"),
	a("follow", "Toggle follow", "follow", "f"),
	a("help", "Show help", "help", "?"),
	a("palette", "Command palette", "commands", "ctrl+p"),
	a("tab1", "Go to Home", "Home", "1"),
	a("tab2", "Go to Tasks", "Tasks", "2"),
	a("tab3", "Go to Calendar", "Calendar", "3"),
	a("tab4", "Go to Learn", "Learn", "4"),
	a("prev", "Previous tab", "prev tab", "["),
	a("next", "Next tab", "next tab", "]"),
	ah("cal-move", "Calendar: move between days", "←↑↓→", "move", "left", "right", "up", "down", "h", "j", "k", "l"),
	ah("month", "Calendar: previous or next month", ",/.", "month", ",", ".", "pgup", "pgdown"),
	a("today", "Calendar: jump to today", "today", "t"),
	a("view", "Calendar: switch month and list view", "view", "v"),
	a("banner", "Demo: toggle scheduler banner", "banner", "b"),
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
	"home":     {"enter", "watch", "stop", "run", "filter", "help"},
	"tasks":    {"enter", "watch", "run", "new", "fork", "help"},
	"sessions": {"enter", "watch", "fork", "stop", "focus"},
	"narrow":   {"enter", "right", "run", "new", "help"},
	"watch":    {"enter:attach and answer", "follow", "up:scroll", "back"},
	"calendar": {"cal-move", "month", "today", "view", "new"},
	"agenda":   {"up:move", "enter:open task", "today", "view:month view", "new"},
	"empty":    {"new", "help", "quit"},
	"other":    {"back", "quit"},
}
