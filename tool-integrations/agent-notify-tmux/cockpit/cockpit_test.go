package cockpit

import (
	"testing"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
)

// TestATableThatDoesNotCheckKeepsNoAgentAway: `restore` and `close` read
// none of the tab's table, so one that `open` refuses cannot keep a borrowed
// agent from being sent home (D-156).
func TestATableThatDoesNotCheckKeepsNoAgentAway(t *testing.T) {
	s := aScene(t)
	if server := s.show(t, Desire{Staged: s.a}); server.Panes[s.a].StandIn == "" {
		t.Fatal("nothing was borrowed, so this tested nothing")
	}
	// The log, which the verbs open, goes nowhere of the developer's.
	t.Setenv("AGENT_NOTIFY_ROOT", t.TempDir())
	// What a key pressed in this server would find in its environment.
	t.Setenv(tmuxserver.ServerVariable, s.tmux.Socket+",1,0")
	t.Setenv(tmuxserver.PaneVariable, "")

	refused := Settings{ListWidth: 3}
	if code := Main([]string{"open"}, s.tmux.Binary, testGlyphs, refused); code == 0 {
		t.Fatal("`open` took a list three columns wide, so this tested nothing")
	}
	if code := Main([]string{"restore"}, s.tmux.Binary, testGlyphs, refused); code != 0 {
		t.Fatalf("`restore` exited %d on a table it does not read", code)
	}
	if got := s.see(t).Panes[s.a]; got.StandIn != "" {
		t.Errorf("the agent is still away: %+v", got)
	}

	s.show(t, Desire{Staged: s.a})
	if code := Main([]string{"close"}, s.tmux.Binary, testGlyphs, refused); code != 0 {
		t.Fatalf("`close` exited %d on a table it does not read", code)
	}
	for _, pane := range s.see(t).Panes {
		if pane.Role != "" || pane.StandIn != "" {
			t.Errorf("%s is left over: %+v", pane.ID, pane)
		}
	}
}
