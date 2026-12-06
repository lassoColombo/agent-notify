package cockpit

import (
	"slices"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/session"
)

// This file is pure: which sessions the list shows, and in what groups.

// Agents is the rows of the list: every agent in a pane of this server
// (tmuxserver.Agents) that the stage could show, most urgent first. One whose
// pane is gone is left out rather than guessed about, and so is one that
// lives in the tab's own window, which cannot be borrowed into itself.
func Agents(records []session.Record, socket string, server Server, list string) []tmuxserver.Agent {
	tab := server.Panes[list].Window
	var agents []tmuxserver.Agent
	for _, agent := range tmuxserver.Agents(records, socket, server.PID) {
		pane, exists := server.Panes[agent.Pane]
		if !exists || pane.Dead || pane.Role != "" || (pane.Window == tab && pane.StandIn == "") {
			continue
		}
		agents = append(agents, agent)
	}
	return agents
}

// Background is every live session that runs in no tmux server and that no
// other integration has placed either, most urgent first: today, the sessions
// Claude runs in its background daemon. A window shows one from whatever pane
// it is in, and nothing says which (D-127), so they have no pane to borrow and
// the list shows them in a group of their own, to be seen and not selected.
//
// PROVISIONAL (D-128), to be revisited. "Outside tmux and placed by nobody"
// stands in for "in the background" only because nothing better is recorded:
// Claude writes nowhere which window shows which background session, and a
// session in a plain terminal that no integration places would land here too.
// Once the window showing a session can be known, the session belongs in the
// groups above, on that window's pane, and this group goes.
func Background(records []session.Record) []session.Record {
	ordered := slices.Clone(records)
	session.ByUrgency(ordered)
	var background []session.Record
	for _, record := range ordered {
		if record.Kernel.Live() && outsideTmux(record) && len(record.DerivedContext) == 0 {
			background = append(background, record)
		}
	}
	return background
}

// outsideTmux is whether the tmux integration's capture ran and found no
// server. A session it never captured for is not known to be outside.
func outsideTmux(record session.Record) bool {
	captured, found := tmuxserver.CapturedOf(record)
	return found && captured.Server == ""
}

// Section is one group of the list: the agents in one state.
type Section struct {
	Kernel session.Kernel
	Agents []tmuxserver.Agent
}

// Sections groups agents by state, in the order they came in, which is by
// urgency. A state this build has never heard of gets a group like any other,
// placed by the rank its records carry (R5, R21).
func Sections(agents []tmuxserver.Agent) []Section {
	var sections []Section
	at := map[session.Kernel]int{}
	for _, agent := range agents {
		kernel := agent.Record.Kernel
		i, seen := at[kernel]
		if !seen {
			i = len(sections)
			at[kernel] = i
			sections = append(sections, Section{Kernel: kernel})
		}
		sections[i].Agents = append(sections[i].Agents, agent)
	}
	return sections
}

// Flatten is the sections' agents in the order the list draws them, which is
// the order the cursor moves through.
func Flatten(sections []Section) []tmuxserver.Agent {
	var agents []tmuxserver.Agent
	for _, section := range sections {
		agents = append(agents, section.Agents...)
	}
	return agents
}
