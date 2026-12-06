package main

import (
	"os"

	"github.com/lassoColombo/agent-notify/hook"
	"github.com/lassoColombo/agent-notify/session"
)

func main() {
	os.Exit(hook.Main(os.Args[1:],
		"agent-notify-codex reads one hook payload on stdin.\n"+
			"  agent-notify-codex install [--print] [--config PATH]\n"+
			"  agent-notify-codex uninstall [--config PATH]\n",
		// The process the agent runs under, for the ancestry walk (§A8.4).
		"codex",
		map[string]func([]string) int{"install": install, "uninstall": uninstall},
		func(payload Payload) (session.Report, bool) {
			report, worth := Translate(payload)
			if !worth {
				return report, false
			}
			// What the thread has spent comes off codex's own rollout, and
			// core counts only the responses it has not counted before
			// (§A7.4.3).
			report.Name = WhatCodexCallsThisThread(payload.SessionID)
			report.Spent = WhatCodexHasSpent(payload.TranscriptPath)
			return report, true
		}))
}
