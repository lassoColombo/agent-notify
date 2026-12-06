// Package cockpit is the agents tab, a tab of tmux given over to agents: the
// selected one's own pane, borrowed from the window it lives in for as long
// as the tab is on screen (D-125), and floating over its top right corner
// every agent in this tmux server, grouped by what it wants from you (D-146).
//
//	agent-notify-tmux cockpit open [client]   show the tab, making it if there is none; on the tab, go back
//	agent-notify-tmux cockpit close           send every agent home and close the tab
//	agent-notify-tmux cockpit restore         send every agent home
//
// and one that the tab runs in its own pane, never a person:
//
//	agent-notify-tmux cockpit list            the list, which decides what the stage shows
//
// What it knows is written in tmux, as options on the panes: the list never
// acts on a memory of what it did, and anything left half done is finished by
// whoever looks next. The way home of a borrowed pane is written there too,
// as hooks, and the server sees to it by itself (D-129). It is run from a key
// and never by core (D-155).
package cockpit

import (
	"fmt"
	"os"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/session"
)

// Main runs one of the verbs above, with what the tmux integration resolved
// for itself, where tmux is and the glyphs, and the tab's own table as the
// user wrote it. `open` and `list` check that table; `close` and `restore`
// read none of it, so that a table that no longer checks cannot keep an agent
// from being sent home (D-156).
func Main(arguments []string, binary string, glyphs session.Palette, settings Settings) int {
	verb := ""
	if len(arguments) > 0 {
		verb = arguments[0]
	}
	var tmux Tmux
	var err error
	switch verb {
	case "open":
		err = open(binary, settings, arguments[1:])
	case "close":
		if tmux, err = serverAskedFrom(binary); err == nil {
			err = Close(tmux, me.Logger())
		}
	case "restore":
		if tmux, err = serverAskedFrom(binary); err == nil {
			_, err = SendHome(tmux, me.Logger())
		}
	case "list":
		err = runList(binary, glyphs, settings)
	default:
		fmt.Fprintf(os.Stderr, "%s cockpit takes one of: open, close, restore\n", tmuxserver.Name)
		return 1
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s cockpit: %v\n", tmuxserver.Name, err)
		return 1
	}
	return 0
}
