package cockpit

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/tool"
)

// Server is what one tmux server holds, as one `list-panes -a` said it. It is
// read afresh before anything is decided, and never remembered across a
// decision (R17, R22).
type Server struct {
	// PID is the server's process, which tells it from one started again on
	// the same socket (D-126).
	PID   int
	Panes map[string]Pane
}

// Pane is one pane and what this program wrote on it.
type Pane struct {
	ID     string
	Window string
	// Active is whether it is its window's active pane.
	Active bool
	// Dead is a pane whose program exited and which `remain-on-exit` kept.
	Dead          bool
	Width, Height int
	// Floating is a pane over its window's layout rather than in it, and Left
	// and Top are where it is, inside its border. tmux reports a floating
	// pane as tiled while its window is zoomed, which hides it [measured on
	// 3.8].
	Floating  bool
	Left, Top int
	// WindowWidth, WindowHeight and WindowZoomed are its window's.
	WindowWidth, WindowHeight int
	WindowZoomed              bool
	// Role is `list` or `stand-in` on the tab's own two panes.
	Role string
	// StandIn and HomeSession are set on a borrowed pane, and Renamed on one
	// whose window has its `automatic-rename` held off: it is that window.
	StandIn, HomeSession, Renamed string
	// AutoRename is whether the pane's window takes its name from its active
	// pane.
	AutoRename bool
	// Views is one per session the pane's window is linked into.
	Views []View
}

// View is a pane's window as one session shows it.
type View struct {
	SessionID, SessionName string
	WindowIndex            int
	// WindowActive is whether the window is that session's current one, and
	// Attached how many terminals are on the session.
	WindowActive bool
	Attached     int
}

var serverFormat = strings.Join([]string{
	"#{pane_id}", "#{window_id}", "#{pane_active}", "#{pane_dead}",
	"#{" + roleOption + "}", "#{" + standInOption + "}", "#{" + homeSessionOption + "}",
	"#{session_id}", "#{session_name}", "#{window_index}", "#{window_active}", "#{session_attached}",
	"#{pid}", "#{pane_width}", "#{pane_height}", "#{automatic-rename}", "#{" + renamedOption + "}",
	"#{window_width}", "#{window_height}", "#{window_zoomed_flag}",
	"#{pane_floating_flag}", "#{pane_left}", "#{pane_top}",
}, tmuxserver.Separator)

const serverFields = 23

// Observe asks the server what it holds.
func (t Tmux) Observe() (Server, error) {
	out, err := t.run("list-panes", "-a", "-F", serverFormat)
	if err != nil {
		return Server{}, err
	}
	return ParseServer(out)
}

// Clients is every terminal attached to the server.
func (t Tmux) Clients() ([]tmuxserver.Client, error) {
	out, err := t.run("list-clients", "-F", tmuxserver.ClientFormat)
	if err != nil {
		return nil, err
	}
	var clients []tmuxserver.Client
	for _, line := range strings.Split(out, "\n") {
		if client, err := tmuxserver.ParseClient(strings.Split(line, tmuxserver.Separator)); err == nil {
			clients = append(clients, client)
		}
	}
	return clients, nil
}

// ParseServer is the pure half of Observe. The parse is the test of whether the
// server answered: anything that is not rows of this format is not believed.
func ParseServer(output string) (Server, error) {
	server := Server{Panes: map[string]Pane{}}
	for _, line := range strings.Split(output, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, tmuxserver.Separator)
		if len(fields) != serverFields || !tmuxserver.IsPaneID(fields[0]) {
			return Server{}, fmt.Errorf("this is not what `list-panes -F` was asked to print: %q",
				tool.Summarise([]byte(line)))
		}
		pane, seen := server.Panes[fields[0]]
		if !seen {
			pane = Pane{
				ID: fields[0], Window: fields[1], Active: fields[2] == "1", Dead: fields[3] == "1",
				Role: fields[4], StandIn: fields[5], HomeSession: fields[6],
				AutoRename: fields[15] == "1", Renamed: fields[16],
			}
			pane.Width, _ = strconv.Atoi(fields[13])
			pane.Height, _ = strconv.Atoi(fields[14])
			pane.WindowWidth, _ = strconv.Atoi(fields[17])
			pane.WindowHeight, _ = strconv.Atoi(fields[18])
			pane.WindowZoomed = fields[19] == "1"
			pane.Floating = fields[20] == "1"
			pane.Left, _ = strconv.Atoi(fields[21])
			pane.Top, _ = strconv.Atoi(fields[22])
		}
		server.PID, _ = strconv.Atoi(fields[12])
		index, _ := strconv.Atoi(fields[9])
		attached, _ := strconv.Atoi(fields[11])
		pane.Views = append(pane.Views, View{
			SessionID: fields[7], SessionName: fields[8], WindowIndex: index,
			WindowActive: fields[10] == "1", Attached: attached,
		})
		server.Panes[pane.ID] = pane
	}
	if len(server.Panes) == 0 {
		// A running server always has a session, and a session a pane.
		return Server{}, fmt.Errorf("no panes at all")
	}
	return server, nil
}

// sorted is the panes by number, so that nothing downstream depends on the
// order a map hands them out in.
func (s Server) sorted() []Pane {
	panes := make([]Pane, 0, len(s.Panes))
	for _, pane := range s.Panes {
		panes = append(panes, pane)
	}
	slices.SortFunc(panes, func(a, b Pane) int { return number(a.ID) - number(b.ID) })
	return panes
}

func number(id string) int {
	n, _ := strconv.Atoi(strings.TrimLeft(id, "%@$"))
	return n
}

// List is the tab's list pane, for a caller that is not the list itself.
func (s Server) List() (Pane, bool) {
	for _, pane := range s.sorted() {
		if pane.Role == roleList {
			return pane, true
		}
	}
	return Pane{}, false
}

// Borrowed is every pane that says it is away from home.
func (s Server) Borrowed() []Pane {
	var borrowed []Pane
	for _, pane := range s.sorted() {
		if pane.StandIn != "" {
			borrowed = append(borrowed, pane)
		}
	}
	return borrowed
}

// holding is whether `standIn` is a stand-in that is still there, which is
// what makes a borrowed pane's way home.
func (s Server) holding(standIn string) bool {
	pane, exists := s.Panes[standIn]
	return exists && pane.Role == roleStandIn
}

// StandIns is every stand-in: the one the tab works with first, then any
// other. That one is the stand-in holding a borrowed pane's place if there is
// one, else the one in the tab's window, else the oldest.
func (s Server) StandIns(tab string) []Pane {
	named := map[string]bool{}
	for _, pane := range s.Borrowed() {
		named[pane.StandIn] = true
	}
	var standIns []Pane
	for _, pane := range s.sorted() {
		if pane.Role == roleStandIn {
			standIns = append(standIns, pane)
		}
	}
	weight := func(pane Pane) int {
		switch {
		case named[pane.ID]:
			return 0
		case pane.Window == tab:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(standIns, func(a, b Pane) int { return weight(a) - weight(b) })
	return standIns
}

// Visible is whether some terminal is showing the window `pane` is in.
func (s Server) Visible(pane string) bool {
	for _, view := range s.Panes[pane].Views {
		if view.Attached > 0 && view.WindowActive {
			return true
		}
	}
	return false
}

// OnScreenAtHome is whether some terminal is showing the window `pane` lives
// in: its own, or the one its stand-in holds its place in while it is away.
// Such a pane is not borrowed, and one that is goes back: nothing is taken
// from under a terminal that is looking at it.
func (s Server) OnScreenAtHome(pane, tab string) bool {
	at, exists := s.Panes[pane]
	if !exists {
		return false
	}
	if standIn, away := s.Panes[at.StandIn]; away {
		at = standIn
	}
	return at.Window != tab && s.Visible(at.ID)
}

// hasWindow is whether a window is still there.
func (s Server) hasWindow(window string) bool {
	for _, pane := range s.Panes {
		if pane.Window == window {
			return true
		}
	}
	return false
}

// Where is `session:window` for a pane, as a person would say it. A borrowed
// pane is where its stand-in is, which is where it lives; and of the sessions
// a window is linked into, the tab's own hidden one is the last choice.
func (s Server) Where(pane string) string {
	at := s.Panes[pane]
	if standIn, away := s.Panes[at.StandIn]; away {
		at = standIn
	}
	if len(at.Views) == 0 {
		return ""
	}
	view := at.Views[0]
	for _, other := range at.Views {
		if other.SessionName != tabSession {
			view = other
			break
		}
	}
	return view.SessionName + ":" + strconv.Itoa(view.WindowIndex)
}

// SessionFor is the session to give a pane a window in, when the place it was
// borrowed from is gone: the session it came from if that is still there, else
// any that is not the tab's own.
func (s Server) SessionFor(home string) string {
	fallback, hidden := "", ""
	for _, pane := range s.sorted() {
		for _, view := range pane.Views {
			switch {
			case view.SessionID == home:
				return home
			case view.SessionName == tabSession:
				hidden = view.SessionID
			case fallback == "":
				fallback = view.SessionID
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return hidden
}

// Stage is the pane the list floats over, the whole tab: the borrowed one, or
// the stand-in while nothing is.
func (s Server) Stage(list string) (string, bool) {
	tab := s.Panes[list].Window
	stage, found := "", false
	for _, pane := range s.sorted() {
		if pane.Window != tab {
			continue
		}
		if pane.StandIn != "" {
			return pane.ID, true
		}
		if pane.Role == roleStandIn && !found {
			stage, found = pane.ID, true
		}
	}
	return stage, found
}

// StageFocused is whether somebody is on the stage: a terminal shows the tab,
// and the list is not its active pane.
func (s Server) StageFocused(list string) bool {
	return s.Visible(list) && !s.Panes[list].Active
}
