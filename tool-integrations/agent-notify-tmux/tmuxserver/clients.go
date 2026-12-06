package tmuxserver

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Client is one terminal attached to the server, and what it is showing.
type Client struct {
	Name    string
	Session string
	// Pane is what the terminal shows: its session's current window's active
	// pane, and Window that window. Empty for a client that is attached to
	// nothing yet.
	Pane, Window string
	// WindowWidth and WindowHeight are that window's size, which is the
	// terminal's.
	WindowWidth, WindowHeight int
	// Activity is when it last did anything, in seconds.
	Activity int64
	// Focused is tmux's word that the terminal itself has the focus. tmux
	// hears it from the terminal's focus reports, which need `focus-events
	// on`; with them off it never hears the focus leave, and keeps saying
	// yes [measured on 3.8].
	Focused bool
	// PID is the client's process, `tmux attach`, under the terminal that
	// draws it.
	PID int
	// Title is what tmux titles the terminal's window, which it does only
	// with `set-titles` on; empty with it off.
	Title string
}

// ClientFormat is what `list-clients -F` is asked to print, one line a
// client. `list-clients` is asked rather than `display-message -c`, which
// fills a format's session and window from its target, not from the client:
// for a window linked into two sessions it names whichever tmux thinks of
// first [measured on 3.8].
var ClientFormat = strings.Join([]string{
	"#{client_name}", "#{session_id}", "#{pane_id}", "#{window_id}", "#{window_width}", "#{window_height}",
	"#{client_activity}", "#{client_flags}", "#{client_pid}", "#{?set-titles,#{T:set-titles-string},}",
}, Separator)

// ParseClient reads the fields of one line of ClientFormat.
func ParseClient(fields []string) (Client, error) {
	if len(fields) != 10 || fields[2] != "" && !IsPaneID(fields[2]) {
		return Client{}, fmt.Errorf("not a client: %q", strings.Join(fields, Separator))
	}
	width, _ := strconv.Atoi(fields[4])
	height, _ := strconv.Atoi(fields[5])
	activity, _ := strconv.ParseInt(fields[6], 10, 64)
	pid, _ := strconv.Atoi(fields[8])
	return Client{
		Name: fields[0], Session: fields[1], Pane: fields[2], Window: fields[3],
		WindowWidth: width, WindowHeight: height, Activity: activity,
		Focused: slices.Contains(strings.Split(fields[7], ","), "focused"),
		PID:     pid, Title: fields[9],
	}, nil
}

// Latest is the most recently used of the clients that `fits` lets through,
// which is the one a key was just typed in.
func Latest(clients []Client, fits func(Client) bool) (Client, bool) {
	var best Client
	found := false
	for _, client := range clients {
		if fits(client) && (!found || client.Activity > best.Activity) {
			best, found = client, true
		}
	}
	return best, found
}
