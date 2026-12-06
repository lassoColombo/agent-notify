package cockpit

import (
	"log/slog"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
)

// Tab is the list's hold on tmux: the server, the list's own pane, and the
// widest the list makes itself, in columns: it is as wide as it asks, up to
// that (D-143). Focus is the jump every display uses, `agent-notify
// focus-session` (D-140).
type Tab struct {
	Tmux      Tmux
	List      string
	ListWidth int
	Logger    *slog.Logger
	Focus     func(key string) error
}

// rounds bounds one Reconcile. Showing another agent is one step; a tab found
// in pieces takes three or four. A server that keeps changing under it is left
// for the next look rather than chased.
const rounds = 8

// Reconcile makes the tab show what is wanted, a step at a time, looking at
// the server before each one. It returns the server as it last saw it. A step
// tmux refuses is logged and not retried here: the next look decides what is
// still to do.
func (t Tab) Reconcile(desire Desire) (Server, error) {
	for round := 0; ; round++ {
		server, err := t.Tmux.Observe()
		if err != nil {
			return Server{}, err
		}
		step, more := Next(server, t.List, Want(server, t.List, desire), min(desire.Width, t.ListWidth), desire.Height)
		if !more {
			return server, nil
		}
		if round == rounds {
			t.Logger.Warn("the tab did not settle", "still to do", step.Why)
			return server, nil
		}
		t.do(step)
	}
}

func (t Tab) do(step Step) {
	out, err := t.Tmux.run(step.Args...)
	if err != nil {
		t.Logger.Warn("tmux refused", "why", step.Why, "problem", err.Error())
		return
	}
	t.Logger.Debug("done", "what", step.Why)
	if step.StandInFor == "" {
		return
	}
	if !tmuxserver.IsPaneID(out) {
		t.Logger.Warn("tmux made a stand-in and did not say which pane it is", "answer", out)
		return
	}
	if _, err := t.Tmux.run(marking(step.StandInFor, t.List, out).argv()...); err != nil {
		t.Logger.Warn("tmux refused", "why", "marking the stand-in "+out, "problem", err.Error())
		return
	}
	// An empty pane shows a cursor until something says otherwise.
	if err := t.Tmux.paint(out, Frame(Showing{Title: nobody}, 0, 0)); err != nil {
		t.Logger.Warn("tmux refused", "why", "the stand-in "+out+" is drawn", "problem", err.Error())
	}
}

// Enter puts the focus on the stage, once the stage shows what is wanted. It
// stays on the list when the stage holds only the stand-in, which takes no
// keys.
func (t Tab) Enter(desire Desire) (Server, error) {
	server, err := t.Reconcile(desire)
	if err != nil {
		return server, err
	}
	stage, found := server.Stage(t.List)
	if !found || server.Panes[stage].Role == roleStandIn {
		return server, nil
	}
	if _, err := t.Tmux.run("select-pane", "-t", stage); err != nil {
		t.Logger.Warn("tmux refused", "why", "the focus goes to the stage", "problem", err.Error())
	}
	return t.Tmux.Observe()
}

// GoTo leaves the tab for the place a session lives in: everything goes home,
// and then core's jump takes it from there, the window manager first and tmux
// after, as a banner's tap and the picker's enter do (D-140). It is asked from
// the list's pane, so the terminal it moves is the one showing the tab.
func (t Tab) GoTo(key string) (Server, error) {
	server, err := t.Reconcile(Desire{Leaving: true})
	if err != nil {
		return server, err
	}
	if err := t.Focus(key); err != nil {
		t.Logger.Warn("cannot focus", "session", key, "problem", err.Error())
	}
	return t.Tmux.Observe()
}
