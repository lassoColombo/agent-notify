package tmuxserver

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lassoColombo/agent-notify/tool"
)

// Timeout bounds one tmux invocation (R18). On expiry a render skips that
// server, a focus answers "not running", and the tab gives the step up: the
// next look at the server decides what is still to do.
const Timeout = 2 * time.Second

// Separator is what a format puts between its fields: the ASCII unit
// separator, which no name of ours contains (core strips control characters
// out of every line it stores), and which tmux passes through untouched — as
// long as it believes its output is UTF-8, which is what `-u` in Run is for
// [measured on 3.8].
const Separator = "\x1f"

// ErrNotThere is a server that is not running: tmux said so as it exited.
// There is nothing on it to draw or to bring, and a render that finds it so
// has not failed. Any other way an invocation goes wrong — tmux too slow to
// answer, or refusing what it was asked — is a failure, and the render that
// met it is drawn again (D-130).
var ErrNotThere = errors.New("not there")

// Run is one tmux invocation on one server, `tmux -u -S <socket> …`, and the
// only thing in this program that runs tmux. A `;` argument separates
// commands within it, as on tmux's own command line; tmux stops at the first
// it refuses and runs none after it [measured on 3.8]. input is what the
// command reads on its stdin, for the one that does.
//
// Both flags belong to tmux itself, not to the command. Without -S the server
// is whichever one $TMUX or the default socket happens to name: this program
// is run by the session-watcher, whose own $TMUX — if it has one — is
// whichever pane happened to start it, and says nothing about the server a
// session is in. Without -u, a tmux whose environment names no UTF-8 locale —
// the session-watcher's, started by launchd with no LANG — prints every
// control and non-ASCII character as `_`: the separator, and the glyphs read
// back off the options (D-123).
func Run(binary, socket string, timeout time.Duration, input []byte, arguments ...string) ([]byte, error) {
	out, err := tool.RunWithInput(binary, timeout, input, append([]string{"-u", "-S", socket}, arguments...)...)
	return out.Stdout, notThere(socket, err)
}

// Argument is a value as Run must be handed it. tmux reads an argument that
// ends in `;` as the end of a command, and `\;` as a `;` that is not
// [measured on 3.8]. A session's name is the agent's and a tab's the user's,
// and either can end in anything.
func Argument(value string) string {
	if strings.HasSuffix(value, ";") {
		return value[:len(value)-1] + `\;`
	}
	return value
}

// notThere names the error of a tmux that found no server as ErrNotThere,
// and only that one. [measured on 3.8] A socket that is not there, or not a
// socket, says `error connecting to`; a socket nobody is listening on says
// `no server running on`. Anything else a running server refuses — a command
// line too long, a target it does not know — is a failure, logged and drawn
// again (D-130).
func notThere(socket string, err error) error {
	var said *tool.SaidNo
	if errors.As(err, &said) && (bytes.Contains(said.Stderr, []byte("no server running on")) ||
		bytes.Contains(said.Stderr, []byte("error connecting to"))) {
		return fmt.Errorf("tmux server %q is %w (%v)", socket, ErrNotThere, err)
	}
	return err
}
