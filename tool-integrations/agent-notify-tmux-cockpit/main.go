// Command agent-notify-tmux-cockpit is a tab of tmux given over to agents:
// the selected one's own pane, borrowed from the window it lives in for as
// long as the tab is on screen (D-125), and floating over its top right
// corner every agent in this tmux server, grouped by what it wants from you
// (D-146).
//
//	agent-notify-tmux-cockpit open [client]   show the tab, making it if there is none; on the tab, go back
//	agent-notify-tmux-cockpit close           send every agent home and close the tab
//	agent-notify-tmux-cockpit restore         send every agent home
//
// and one that the tab runs in its own pane, never a person:
//
//	agent-notify-tmux-cockpit list            the list, which decides what the stage shows
//
// What it knows is written in tmux, as options on the panes: the list never
// acts on a memory of what it did, and anything left half done is finished by
// whoever looks next. The way home of a borrowed pane is written there too,
// as hooks, and the server sees to it by itself (D-129). It is run from a key
// and never by core.
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/lassoColombo/agent-notify/subscribe"
)

func main() {
	os.Exit(subscribe.Main(me, subscribe.Commands{
		Named: map[string]func([]string) int{
			"open":    func(arguments []string) int { return fail(open(arguments)) },
			"close":   func([]string) int { return fail(outside(Close)) },
			"restore": func([]string) int { return fail(outside(sendHome)) },
			"list":    func([]string) int { return fail(runList()) },
		},
		Default: func(arguments []string) int {
			fmt.Fprintf(os.Stderr, "%s takes one of: open, close, restore\n", Name)
			return 1
		},
	}, os.Args[1:]))
}

func fail(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "%s: %v\n", Name, err)
	return 1
}

// server is the tmux server a command given from a key or a shell is about:
// the one $TMUX names, which tmux sets for `run-shell` too.
func server() (Tmux, Resolved, error) {
	settings, err := Read(me)
	if err != nil {
		return Tmux{}, Resolved{}, err
	}
	socket, found := SocketOf(os.Getenv("TMUX"))
	if !found {
		return Tmux{}, Resolved{}, errors.New("run this from inside tmux: $TMUX does not name a server")
	}
	return Tmux{Binary: settings.Binary, Socket: socket}, settings, nil
}

func open(arguments []string) error {
	tmux, settings, err := server()
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	client := ""
	if len(arguments) > 0 {
		client = arguments[0]
	}
	return Open(tmux, client, settings.TabName, []string{executable, "list"})
}

// outside runs what is asked of the tab from outside it.
func outside(act func(Tmux, *slog.Logger) error) error {
	tmux, _, err := server()
	if err != nil {
		return err
	}
	return act(tmux, me.Logger())
}

func sendHome(tmux Tmux, logger *slog.Logger) error {
	_, err := SendHome(tmux, logger)
	return err
}
