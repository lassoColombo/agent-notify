package tmuxserver

import (
	"strings"
	"testing"
)

// TestAClientIsReadOffItsLine, with the focus found among tmux's flags and a
// terminal attached to nothing yet read as showing no pane.
func TestAClientIsReadOffItsLine(t *testing.T) {
	line := strings.Join([]string{
		"/dev/ttys004", "$1", "%7", "@3", "160", "40", "1765000000", "attached,focused,UTF-8", "4242", "home | 1",
	}, Separator)
	got, err := ParseClient(strings.Split(line, Separator))
	want := Client{
		Name: "/dev/ttys004", Session: "$1", Pane: "%7", Window: "@3", WindowWidth: 160, WindowHeight: 40,
		Activity: 1765000000, Focused: true, PID: 4242, Title: "home | 1",
	}
	if err != nil || got != want {
		t.Errorf("ParseClient = %+v, %v, want %+v", got, err, want)
	}

	nowhere := strings.Split(strings.Join([]string{"/dev/ttys005", "", "", "", "", "", "0", "", "4243", ""}, Separator), Separator)
	if got, err := ParseClient(nowhere); err != nil || got.Pane != "" || got.Focused {
		t.Errorf("a client attached to nothing = %+v, %v", got, err)
	}
	for _, fields := range [][]string{nil, {"/dev/ttys004", "$1"}, {"/dev/ttys004", "$1", "7", "@3", "160", "40", "0", "", "1", ""}} {
		if got, err := ParseClient(fields); err == nil {
			t.Errorf("%q was read as %+v", fields, got)
		}
	}
}

// TestTheLatestOfThoseThatFit: the terminal used last, of the ones let through.
func TestTheLatestOfThoseThatFit(t *testing.T) {
	clients := []Client{{Name: "a", Activity: 1}, {Name: "b", Activity: 3}, {Name: "c", Activity: 2}}
	if got, found := Latest(clients, func(Client) bool { return true }); !found || got.Name != "b" {
		t.Errorf("the latest of all = %+v, %v", got, found)
	}
	if got, found := Latest(clients, func(c Client) bool { return c.Name != "b" }); !found || got.Name != "c" {
		t.Errorf("the latest but b = %+v, %v", got, found)
	}
	if _, found := Latest(clients, func(Client) bool { return false }); found {
		t.Error("one was found among none that fit")
	}
}
