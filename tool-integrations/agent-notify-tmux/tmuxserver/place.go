// Package tmuxserver is what the marks, the focus and the agents tab all know
// about a tmux server, each of them once: the two variables tmux puts in every
// pane's environment, as the hook captures them and as a record carries them
// (this file); how tmux is run on one server (run.go); which agent is in which
// of its panes (agents.go); and the terminals attached to it (clients.go).
package tmuxserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/lassoColombo/agent-notify/session"
)

// Name is the integration's, and so the key core files the capture under on
// a record.
const Name = "tmux"

// The two variables. This is the only place they are written down, and
// Current the only place they are read.
//
// `TMUX` is `<socket>,<server pid>,<session index>`. The socket names the
// server, and every invocation passes it as `-S`. The pid says which server:
// one started again on the same socket numbers its panes from %0 again, so a
// pane id means something only beside it. The session index is the session
// the pane was STARTED in, which `move-pane` makes stale, and it is read only
// to find the terminal a focus was asked from.
// `TMUX_PANE` is `%<n>`, unique per server for the life of the pane.
const (
	ServerVariable = "TMUX"
	PaneVariable   = "TMUX_PANE"
)

// Captured is what `capture-environment` returns: exactly what the environment
// said. Nothing here asks tmux anything: this runs inside the agent's process
// tree, on the path the agent waits on (R1, R3).
type Captured struct {
	Server string `json:"TMUX"`
	Pane   string `json:"TMUX_PANE"`
}

// Current is the two variables as this process has them: an agent's hook, a
// focus asked from a pane, the tab's list in its own.
func Current() Captured {
	return Captured{Server: os.Getenv(ServerVariable), Pane: os.Getenv(PaneVariable)}
}

// Capture answers `capture-environment`. A session outside tmux captures two
// empty strings, which is not an error.
func Capture() (any, error) { return Current(), nil }

// Place is where a session lives: one pane of one tmux server. It is also
// the coordinates, because there is nothing to add to it that would still be
// true after the pane moved — which session and window hold it is asked of
// tmux at the moment of use (R17).
type Place struct {
	Socket string `json:"socket"`
	// Server is the server's pid.
	Server int    `json:"server"`
	Pane   string `json:"pane"`
}

// Place reads the capture. A process of tmux that is not in a pane — a
// popup, a `run-shell` — has `$TMUX` and no `$TMUX_PANE` [measured on 3.8],
// and is nowhere.
func (c Captured) Place() (Place, error) {
	if c.Server == "" {
		return Place{}, errors.New(ServerVariable + " is empty, which is outside tmux")
	}
	if c.Pane == "" {
		return Place{}, errors.New(PaneVariable + " is empty, which is in tmux and outside any pane: a popup, or a run-shell")
	}
	socket, pid, _, found := ServerOf(c.Server)
	if !found {
		return Place{}, fmt.Errorf("%s was %q, which does not name a server", ServerVariable, c.Server)
	}
	if !IsPaneID(c.Pane) {
		return Place{}, fmt.Errorf("%s was %q, which is not a pane id", PaneVariable, c.Pane)
	}
	return Place{Socket: socket, Server: pid, Pane: c.Pane}, nil
}

// Interpret answers `interpret-environment`, and is the whole of placing. It
// asks tmux nothing: the capture already says which pane of which server, and
// anything tmux could add would be stale by the first `move-pane`. So it
// cannot fail for a server that is slow or busy, which would leave the session
// unplaced for good (D-109).
//
// A session outside tmux, or in a popup, is in no pane, and that is an
// answer rather than a failure: nil, which core stores and never asks about
// again (D-135).
func Interpret(captured json.RawMessage) (any, error) {
	var given Captured
	if err := json.Unmarshal(captured, &given); err != nil {
		return nil, fmt.Errorf("what was captured is not this program's: %w", err)
	}
	if given.Server == "" || given.Pane == "" {
		return nil, nil
	}
	return given.Place()
}

// PlaceIn reads the coordinates core hands back, which are what Interpret
// answered.
func PlaceIn(coordinates json.RawMessage) (Place, bool) {
	var place Place
	if err := json.Unmarshal(coordinates, &place); err != nil {
		return Place{}, false
	}
	return place, place.Socket != "" && place.Server > 0 && IsPaneID(place.Pane)
}

// CapturedOf reads the capture off a record, and is false when the capture
// never ran for it.
func CapturedOf(record session.Record) (Captured, bool) {
	blob, present := record.CapturedContext.By[Name]
	if !present {
		return Captured{}, false
	}
	var captured Captured
	if err := json.Unmarshal(blob, &captured); err != nil {
		return Captured{}, false
	}
	return captured, true
}

// PlaceOf is the pane a record's capture names.
func PlaceOf(record session.Record) (Place, bool) {
	captured, found := CapturedOf(record)
	if !found {
		return Place{}, false
	}
	place, err := captured.Place()
	return place, err == nil
}

// ServerOf takes a `TMUX` value apart. It is cut from the right, because the
// two fields after the socket are numbers and the path is whatever the user's
// TMUX_TMPDIR made it.
// The session comes back spelled as tmux spells a session id.
func ServerOf(value string) (socket string, pid int, sessionID string, found bool) {
	rest, index, found := cutLast(value, ",")
	if !found || !digits(index) {
		return "", 0, "", false
	}
	socket, number, found := cutLast(rest, ",")
	if !found || !digits(number) || socket == "" {
		return "", 0, "", false
	}
	pid, err := strconv.Atoi(number)
	if err != nil || pid <= 0 {
		return "", 0, "", false
	}
	return socket, pid, "$" + index, true
}

// IsPaneID is `%` and a number, the only form of pane id tmux hands out.
func IsPaneID(pane string) bool {
	number, found := strings.CutPrefix(pane, "%")
	return found && digits(number)
}

func cutLast(s, separator string) (string, string, bool) {
	at := strings.LastIndex(s, separator)
	if at < 0 {
		return s, "", false
	}
	return s[:at], s[at+len(separator):], true
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
