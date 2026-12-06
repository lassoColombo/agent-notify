package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/tool"
)

// Tmux is tmux as the marks and the focus run it: on whichever server a
// record names, asked afresh each time (R17).
type Tmux struct {
	Binary  string
	Timeout time.Duration
}

// Server is one tmux server as one look found it.
type Server struct {
	// PID is the server's process.
	PID int
	// Panes is every pane, and what our options say on it.
	Panes map[string]Mark
	// Views is, for every pane, its window as each session it is linked into
	// holds it.
	Views map[string][]View
	// Clients is every terminal attached.
	Clients []tmuxserver.Client
}

// View is a pane's window as one session holds it.
type View struct {
	Session, Window string
	// LastAttached is when a terminal was last attached to the session, in
	// seconds; zero for one nobody ever was, as a hidden session is.
	LastAttached int64
}

// The two halves of one look. Each line says which it is, because the two
// commands answer as one output.
var (
	paneFormat = strings.Join([]string{
		"pane", "#{pid}", "#{pane_id}",
		"#{" + stateOption + "}", "#{" + glyphOption + "}", "#{" + nameOption + "}",
		"#{session_id}", "#{window_id}", "#{session_last_attached}",
	}, tmuxserver.Separator)
	clientFormat = "client" + tmuxserver.Separator + tmuxserver.ClientFormat
)

const paneFields = 9

// Look asks a server, in one invocation, what its panes say and who is
// looking at it. The parse is the test of whether the server answered: one
// that is not running exits 1 and says so on stderr, and anything that is not
// lines of these formats is not believed, whatever the exit code.
func (t Tmux) Look(socket string) (Server, error) {
	out, err := t.run(socket, "list-panes", "-a", "-F", paneFormat, ";", "list-clients", "-F", clientFormat)
	if err != nil {
		return Server{}, err
	}
	server, err := ParseServer(out)
	if err != nil {
		return Server{}, fmt.Errorf("tmux server %q answered what it was not asked for (%q)", socket, tool.Summarise(out))
	}
	return server, nil
}

// ParseServer is the pure half of Look. A pane is listed once for every
// session its window is linked into, with the same options each time.
func ParseServer(output []byte) (Server, error) {
	server := Server{Panes: map[string]Mark{}, Views: map[string][]View{}}
	for _, line := range strings.Split(strings.TrimRight(string(output), "\n"), "\n") {
		if line == "" {
			continue
		}
		// A name of ours never holds the separator: core strips control
		// characters out of every line it stores.
		field := strings.Split(line, tmuxserver.Separator)
		switch {
		case field[0] == "pane" && len(field) == paneFields:
			pid, err := strconv.Atoi(field[1])
			if err != nil || pid <= 0 || !tmuxserver.IsPaneID(field[2]) {
				return Server{}, fmt.Errorf("not a pane: %q", line)
			}
			server.PID = pid
			server.Panes[field[2]] = Mark{State: field[3], Glyph: field[4], Name: field[5]}
			attached, _ := strconv.ParseInt(field[8], 10, 64)
			server.Views[field[2]] = append(server.Views[field[2]],
				View{Session: field[6], Window: field[7], LastAttached: attached})
		case field[0] == "client":
			client, err := tmuxserver.ParseClient(field[1:])
			if err != nil {
				return Server{}, err
			}
			server.Clients = append(server.Clients, client)
		default:
			return Server{}, fmt.Errorf("not a line of either format: %q", line)
		}
	}
	if len(server.Panes) == 0 {
		// A running server always has a session, and a session always has a
		// pane, so an empty answer is not an empty server.
		return Server{}, fmt.Errorf("no panes at all")
	}
	return server, nil
}

// Do runs one invocation, which may be several commands joined by `;`.
func (t Tmux) Do(socket string, args []string) error {
	_, err := t.run(socket, args...)
	return err
}

func (t Tmux) run(socket string, args ...string) ([]byte, error) {
	return tmuxserver.Run(t.Binary, socket, t.Timeout, nil, args...)
}
