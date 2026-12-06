package tmuxserver

import (
	"slices"

	"github.com/lassoColombo/agent-notify/session"
)

// Agent is a live session and the pane its agent runs in.
type Agent struct {
	Record session.Record
	Pane   string
}

// Agents is every live session whose capture names a pane of this server,
// most urgent first, and one for a pane. It is the one rule for whose pane
// is whose, which the marks and the agents tab both draw from: a rule each
// kept for itself would one day mark a pane for one session and list it for
// another.
//
// This server is the socket and the pid both, because a server started again
// on the same socket hands the same pane ids out again from `%0` (D-126).
// Two records claiming one pane is an agent restarted in it before core
// noticed the first one end, and the more urgent of the two has it. Whether
// the pane is still there is for whoever has looked at the server.
func Agents(records []session.Record, socket string, server int) []Agent {
	// Sorted here rather than trusted from the caller: which of two claims
	// wins must not depend on the order they were handed over in, and it is
	// the one rule every display orders with (R24).
	ordered := slices.Clone(records)
	session.ByUrgency(ordered)

	var agents []Agent
	claimed := map[string]bool{}
	for _, record := range ordered {
		place, found := PlaceOf(record)
		if !found || place.Socket != socket || place.Server != server ||
			!record.Kernel.Live() || claimed[place.Pane] {
			continue
		}
		claimed[place.Pane] = true
		agents = append(agents, Agent{Record: record, Pane: place.Pane})
	}
	return agents
}
