package main

import (
	"os"

	"github.com/lassoColombo/agent-notify/hook"
	"github.com/lassoColombo/agent-notify/session"
)

func main() {
	os.Exit(hook.Main(os.Args[1:],
		"agent-notify-claude reads one hook payload on stdin.\n"+
			"  agent-notify-claude install [--print] [--settings PATH]\n"+
			"  agent-notify-claude uninstall [--settings PATH]\n",
		// The process the agent runs under, for the ancestry walk (§A8.4).
		"claude",
		map[string]func([]string) int{"install": install, "uninstall": uninstall},
		func(payload Payload) (session.Report, bool) {
			report, worth := Translate(payload)
			if !worth {
				return report, false
			}
			// The tail is read on every hook worth recording, because the
			// responses on it, and the title among them, are new on every one.
			return Labelled(report,
				WhatClaudeKnowsAboutThisSession(payload.SessionID),
				WhatTheTranscriptSays(payload.TranscriptPath),
				WhatThisSessionContinues(payload)), true
		}))
}
