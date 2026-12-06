package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/container"
)

// NotAttached: the server is running, the pane is there, and no terminal is
// attached to the server. Its next move is `tmux attach`, which is neither
// "prune the record" nor "start tmux", so it is its own word (§A11.3).
const NotAttached = container.Problem("not-attached")

// Asker is where a focus was asked from, when that is inside the pane's own
// server: the pane it was asked from, if it was asked from one, and the
// session `$TMUX` names. A popup — the picker's — has `$TMUX` and no
// `$TMUX_PANE` [measured on 3.8]; for it the session is the one of the
// terminal that opened it.
type Asker struct {
	Pane, Session string
}

// askedFrom is this process's own place, if it is in the pane's server: the
// same socket, and the same server on it.
func askedFrom(place tmuxserver.Place) Asker {
	here := tmuxserver.Current()
	socket, pid, sessionID, found := tmuxserver.ServerOf(here.Server)
	if !found || socket != place.Socket || pid != place.Server {
		return Asker{}
	}
	asker := Asker{Session: sessionID}
	if tmuxserver.IsPaneID(here.Pane) {
		asker.Pane = here.Pane
	}
	return asker
}

// Choose is the terminal a focus moves. A focus is somebody wanting to see a
// pane, and what has to change is the screen in front of them, so it is
// decided which screen that is before anything else:
//
//   - asked from inside the server, the terminal it was asked from: the one
//     showing the pane it was asked from, or, from a popup, one on the
//     session it was opened in. Even when another terminal already shows the
//     agent: that one is not the screen in front of the person asking (D-123).
//   - asked from anywhere else (a banner, a script), the terminal that has
//     the focus, and failing that the one used last, which is the one tmux
//     itself would pick.
//
// Of several that qualify, the one used last. A focus handed a window moves
// that window's terminal instead (D-141).
func Choose(clients []tmuxserver.Client, asker Asker) (tmuxserver.Client, bool) {
	if client, found := askedThrough(clients, asker); found {
		return client, true
	}
	if client, found := tmuxserver.Latest(clients, func(c tmuxserver.Client) bool { return c.Focused }); found {
		return client, true
	}
	return tmuxserver.Latest(clients, func(tmuxserver.Client) bool { return true })
}

// askedThrough is the terminal a focus was asked from, when it was asked from
// inside the server.
func askedThrough(clients []tmuxserver.Client, asker Asker) (tmuxserver.Client, bool) {
	if asker.Pane != "" {
		if client, found := tmuxserver.Latest(clients, func(c tmuxserver.Client) bool { return c.Pane == asker.Pane }); found {
			return client, true
		}
	}
	if asker.Session != "" {
		return tmuxserver.Latest(clients, func(c tmuxserver.Client) bool { return c.Session == asker.Session })
	}
	return tmuxserver.Client{}, false
}

// Showing is the terminals already on a session the pane's window is in, as
// the windows they are drawn in: for a window manager to bring one forward
// before a focus moves it, rather than move the terminal asked from (D-141).
// The terminal asked from comes first, if it is one of them; then the one used
// last.
func Showing(server Server, place tmuxserver.Place, asker Asker) []container.Window {
	sessions := map[string]bool{}
	for _, view := range server.Views[place.Pane] {
		sessions[view.Session] = true
	}
	var showing []tmuxserver.Client
	for _, client := range server.Clients {
		if sessions[client.Session] {
			showing = append(showing, client)
		}
	}
	first, asked := askedThrough(showing, asker)
	slices.SortStableFunc(showing, func(a, b tmuxserver.Client) int {
		if asked && (a.Name == first.Name) != (b.Name == first.Name) {
			if a.Name == first.Name {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Activity, a.Activity)
	})
	windows := make([]container.Window, 0, len(showing))
	for _, client := range showing {
		windows = append(windows, container.Window{ID: client.Name, PID: client.PID, Title: client.Title})
	}
	return windows
}

// WindowsShowing is Showing for the pane the coordinates name. A pane that is
// not there, or a server that is not, is shown by nothing: the focus that
// follows says which.
func WindowsShowing(tmux Tmux, coordinates json.RawMessage) ([]container.Window, error) {
	place, ours := tmuxserver.PlaceIn(coordinates)
	if !ours {
		return nil, nil
	}
	server, err := tmux.Look(place.Socket)
	if err != nil || goneFrom(server, place) != "" {
		return nil, nil
	}
	return Showing(server, place, askedFrom(place)), nil
}

// Through is the session a terminal is sent through to see a pane, of those
// the pane's window is linked into: the terminal's own when it is one of
// them, else the one a terminal was attached to last. A session nobody was
// ever attached to — the agents tab's hidden `_agents` — is the last choice,
// and a terminal is never left in one while another holds the window.
//
// It is named because tmux, given a pane alone, picks the session that was
// active last, and the agents tab's hidden session is active whenever the tab
// is made [measured on 3.8].
func Through(views []View, client tmuxserver.Client) (View, bool) {
	var best View
	found := false
	for _, view := range views {
		if view.Session == client.Session {
			return view, true
		}
		if !found || view.LastAttached > best.LastAttached {
			best, found = view, true
		}
	}
	return best, found
}

// Focus brings the pane in front of one terminal, then reads back that it is.
// tmux answers once it has acted, so nothing is waited for; but an exit code
// is not evidence that anybody's screen changed.
//
// `switch-client -t <session>:<window>.<pane>` is the session, the window and
// the pane in one command, unzooming a window zoomed on another pane
// [measured on 3.8].
//
// Handed a window, it moves that window's terminal. One that has detached
// since it was named is not there to move, and the terminal is chosen as it
// would have been without it.
func Focus(tmux Tmux, coordinates json.RawMessage, window *container.Window) (container.Outcome, error) {
	place, ours := tmuxserver.PlaceIn(coordinates)
	if !ours {
		return container.Failed(container.NeverPlaced, "these are not this program's coordinates"), nil
	}
	server, err := tmux.Look(place.Socket)
	if err != nil {
		return container.Failed(container.NotRunning, err.Error()), nil
	}
	if gone := goneFrom(server, place); gone != "" {
		return container.Failed(container.PlaceIsGone, gone), nil
	}

	client, found := Choose(server.Clients, askedFrom(place))
	if window != nil {
		if named, there := tmuxserver.Latest(server.Clients, func(c tmuxserver.Client) bool { return c.Name == window.ID }); there {
			client = named
		}
	}
	if !found {
		return container.Failed(NotAttached, fmt.Sprintf(
			"no terminal is attached to tmux server %q, so there is nothing here to bring — "+
				"`tmux -S %s attach` first", place.Socket, place.Socket)), nil
	}
	if client.Pane == place.Pane {
		return container.Done(), nil
	}
	through, _ := Through(server.Views[place.Pane], client)

	target := through.Session + ":" + through.Window + "." + place.Pane
	if err := tmux.Do(place.Socket, []string{"switch-client", "-c", client.Name, "-t", target}); err != nil {
		return container.Failed(container.Refused, err.Error()), nil
	}
	server, err = tmux.Look(place.Socket)
	if err != nil {
		return container.Failed(container.NotRunning, err.Error()), nil
	}
	for _, now := range server.Clients {
		if now.Name == client.Name && now.Pane == place.Pane && now.Session == through.Session {
			return container.Done(), nil
		}
	}
	return container.Failed(container.Refused, fmt.Sprintf(
		"tmux took switch-client and terminal %s does not show pane %s through session %s",
		client.Name, place.Pane, through.Session)), nil
}

// Focused answers whether a person is looking at the pane. Anything that
// cannot be established is `cannot-tell` rather than `no` (R27).
func Focused(tmux Tmux, coordinates json.RawMessage) (container.Verdict, error) {
	place, ours := tmuxserver.PlaceIn(coordinates)
	if !ours {
		return container.Verdict{Answer: container.CannotTell,
			Detail: "these are not this program's coordinates"}, nil
	}
	server, err := tmux.Look(place.Socket)
	if err != nil {
		return container.Verdict{Answer: container.CannotTell, Detail: err.Error()}, nil
	}
	return Verdict(server, place), nil
}

// Verdict is the pure half of Focused: the pane is in front when a terminal
// shows it and that terminal has the focus. What no format says is whether a
// popup is open over it.
func Verdict(server Server, place tmuxserver.Place) container.Verdict {
	if gone := goneFrom(server, place); gone != "" {
		return container.Verdict{Answer: container.No, Detail: gone}
	}
	detail := fmt.Sprintf("no terminal shows pane %s", place.Pane)
	for _, client := range server.Clients {
		if client.Pane != place.Pane {
			continue
		}
		if client.Focused {
			return container.Verdict{Answer: container.Yes}
		}
		detail = fmt.Sprintf("terminal %s shows pane %s, and is not the one with the focus", client.Name, place.Pane)
	}
	return container.Verdict{Answer: container.No, Detail: detail}
}

// goneFrom says why the pane is not in this server, or nothing if it is.
func goneFrom(server Server, place tmuxserver.Place) string {
	if server.PID != place.Server {
		return fmt.Sprintf("tmux server %q has been started again since pane %s was in it", place.Socket, place.Pane)
	}
	if _, there := server.Panes[place.Pane]; !there {
		return fmt.Sprintf("pane %s is not in tmux server %q any more", place.Pane, place.Socket)
	}
	return ""
}
