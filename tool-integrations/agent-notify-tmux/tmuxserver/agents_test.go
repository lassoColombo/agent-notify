package tmuxserver

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/lassoColombo/agent-notify/session"
)

const home = "/tmp/tmux-501/default"

func in(name string, kernel session.Kernel, socket string, server int, pane string) session.Record {
	blob, _ := json.Marshal(Captured{Server: socket + "," + strconv.Itoa(server) + ",0", Pane: pane})
	return session.Record{
		Key:    session.Key{Host: "h", Agent: "claude", SessionID: name},
		Name:   name,
		Kernel: kernel, Rank: kernel.Rank(),
		CapturedContext: session.CapturedContext{By: map[string]json.RawMessage{Name: blob}},
	}
}

// TestWhoseEachPaneIs is the one rule the marks and the agents tab share: a
// live session, in this server by its socket and its pid both, one for a
// pane and the more urgent of two, whatever order they were handed over in.
func TestWhoseEachPaneIs(t *testing.T) {
	records := []session.Record{
		in("idle in %3", session.Idle, home, 42, "%3"),
		in("blocked in %3", session.BlockedOnYou, home, 42, "%3"),
		in("working in %4", session.Working, home, 42, "%4"),
		in("ended in %5", session.Ended, home, 42, "%5"),
		in("another socket", session.Working, "/tmp/tmux-501/other", 42, "%6"),
		in("the server before", session.Working, home, 41, "%7"),
		{Name: "outside tmux", Kernel: session.Working, Rank: session.RankWorking},
	}
	want := []string{"blocked in %3 %3", "working in %4 %4"}
	for range 2 {
		var got []string
		for _, agent := range Agents(records, home, 42) {
			got = append(got, agent.Record.Name+" "+agent.Pane)
		}
		if !slices.Equal(got, want) {
			t.Errorf("agents = %q, want %q", got, want)
		}
		slices.Reverse(records)
	}
}
