package cockpit

import (
	"errors"
	"strings"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
)

// What this program writes into tmux, which is all it remembers: a tab that
// is restarted, `restore`, and the hooks the server runs by itself all read
// the state back from here.
const (
	// tabSession is the hidden session the tab is born in. Every session that
	// shows the tab has it linked, so killing one of those only unlinks it;
	// and since tmux refuses a second session of the same name, making it is
	// also what keeps two tabs from being opened at once.
	tabSession = "_agents"

	// tabOption is on the tab's window, for the tmux configuration's keys.
	tabOption = "@agent-notify-tab"
	// roleOption is on the tab's own two panes.
	roleOption  = "@agent-notify-tab-role"
	roleList    = "list"
	roleStandIn = "stand-in"

	// What a borrowed pane carries while it is away: the pane holding its
	// place, and the session that place is in, where an agent whose place is
	// lost is given a window of its own. And, when the window it lives in was
	// taking its name from it, that window, whose `automatic-rename` is held
	// off until the pane is back: the name would otherwise be the stand-in's.
	standInOption     = "@agent-notify-stand-in"
	homeSessionOption = "@agent-notify-home-session"
	renamedOption     = "@agent-notify-renamed"

	// hookName is the name the tab's hooks are stored under, each a member of
	// the hook it is on, so that they are replaced and removed without
	// touching anybody else's.
	hookName = "agent-notify-tab"

	// wakeKey is the key that makes the list look at the server, and the one
	// the tab's hooks type into its pane (`send-keys`) to say that something
	// moved. A key rather than a `wait-for` channel, which is what tmux has
	// for this, because neither form of one both keeps every signal and
	// stays quiet: of two signals nobody was waiting for the second cancels
	// the first, and of two unlocks the second is an error, which a hook
	// shows on the status line [measured on 3.8]. Keys wait in the pane's
	// terminal until they are read.
	wakeKey = "F12"
)

// events are the hooks under which a terminal can come to show another
// window: a session changing its window, a terminal changing its session,
// arriving or going, and two windows trading places, which changes what a
// session's current index holds and fires none of the others [measured on
// 3.8].
var events = []string{
	"session-window-changed", "client-session-changed",
	"client-attached", "client-detached", "after-swap-window",
}

// Tmux is one server: the one the tab is in, or the one a key was pressed in.
type Tmux struct {
	Binary string
	Socket string
}

// run is one tmux invocation on that server (tmuxserver.Run), and what it
// printed.
func (t Tmux) run(arguments ...string) (string, error) {
	out, err := tmuxserver.Run(t.Binary, t.Socket, tmuxserver.Timeout, nil, arguments...)
	return strings.TrimRight(string(out), "\n"), err
}

// paint writes bytes into an empty pane, as if a program in it had printed
// them: `display-message -I` reads them from stdin.
func (t Tmux) paint(pane string, frame string) error {
	_, err := tmuxserver.Run(t.Binary, t.Socket, tmuxserver.Timeout, []byte(frame), "display-message", "-I", "-t", pane)
	return err
}

// serverAskedFrom is the tmux server a command given from a key or a shell is
// about: the one $TMUX names, which tmux sets for `run-shell` too.
func serverAskedFrom(binary string) (Tmux, error) {
	socket, _, _, found := tmuxserver.ServerOf(tmuxserver.Current().Server)
	if !found {
		return Tmux{}, errors.New("run this from inside tmux: $TMUX does not name a server")
	}
	return Tmux{Binary: binary, Socket: socket}, nil
}
