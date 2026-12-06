// Command agent-notify-tmux is agent-notify's tmux integration: it writes
// each agent's state, glyph and name on the pane it runs in, it places and
// focuses sessions, and `agent-notify-tmux cockpit` is the agents tab
// (package cockpit). One program because all three read the same two
// variables and drive the same tool (D-155); wanting the marks without focus
// is a matter of leaving it out of `containers`, and the tab is started from a
// key or not at all. Being on PATH is the whole of installing it (D-102).
package main

import (
	"github.com/lassoColombo/agent-notify-tmux/cockpit"
	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/subscribe"
	"github.com/lassoColombo/agent-notify/tool"
)

// Name is the config table, the entry in `containers`, and the key of
// this program's section of a record.
const Name = tmuxserver.Name

var me = subscribe.Integration{
	Name:   Name,
	WakeOn: WhatToWakeFor(),
	// Ended sessions too: a server whose agents have all ended still carries
	// their marks, and only a record that places a session there brings the
	// render back to that server to take them off.
	WantEnded: true,
	Reads:     tmuxserver.Capture,
}

// WhatToWakeFor is what a mark can show. A test moves one record field at a
// time and fails when a different plan comes out for something not named here
// (D-73). `captured_context` is where the pane lives.
func WhatToWakeFor() []string {
	return []string{"kernel", "detail", "rank", "name", "cwd", "captured_context"}
}

// Settings is `integrations.tmux.settings`; a key not declared here is
// refused by name.
type Settings struct {
	// Tmux is where tmux is, when it is not on this process's PATH (D-101).
	Tmux string `yaml:"tmux"`
	// Glyphs is the user's table, keyed on `kernel` or `kernel/detail`,
	// layered over session.DefaultGlyphs. The marks and the agents tab both
	// draw from it.
	Glyphs map[string]string `yaml:"glyphs"`
	// Cockpit is the agents tab's own table, resolved only when the tab runs.
	Cockpit cockpit.Settings `yaml:"cockpit"`
}

type Resolved struct {
	Tmux    Tmux
	Glyphs  session.Palette
	Cockpit cockpit.Settings
}

func Read(given subscribe.Integration) (Resolved, error) {
	var settings Settings
	if err := given.Settings(&settings); err != nil {
		return Resolved{}, err
	}
	binary, err := tool.Find("integrations."+Name+".settings.tmux", "tmux", settings.Tmux)
	if err != nil {
		return Resolved{}, err
	}
	return Resolved{
		Tmux:    Tmux{Binary: binary, Timeout: tmuxserver.Timeout},
		Glyphs:  session.NewPalette(session.DefaultGlyphs, settings.Glyphs),
		Cockpit: settings.Cockpit,
	}, nil
}
