package cockpit

import "log/slog"

// SendHome gives back everything borrowed, whoever asks: `restore`, and the
// first half of closing the tab.
func SendHome(tmux Tmux, logger *slog.Logger) (Server, error) {
	server, err := tmux.Observe()
	if err != nil {
		return Server{}, err
	}
	for _, step := range Leaving(server) {
		if _, err := tmux.run(step.Args...); err != nil {
			logger.Warn("tmux refused", "why", step.Why, "problem", err.Error())
			continue
		}
		logger.Debug("done", "what", step.Why)
	}
	return server, nil
}

// Close sends everything home, takes the hooks away and then closes the tab's
// own two panes, the stand-ins first: no agent is in the tab's window by the
// time it goes. A pane somebody else put there keeps the window open, and is
// left alone.
func Close(tmux Tmux, logger *slog.Logger) error {
	server, err := SendHome(tmux, logger)
	if err != nil {
		return err
	}
	// One invocation: [measured on 3.8] taking away a hook that is not there
	// is not refused, so nothing stops it partway.
	_, _ = tmux.run(unwatching().argv()...)
	var lists []string
	for _, pane := range server.sorted() {
		switch pane.Role {
		case roleStandIn:
			_, _ = tmux.run("kill-pane", "-t", pane.ID)
		case roleList:
			lists = append(lists, pane.ID)
		}
	}
	for _, pane := range lists {
		_, _ = tmux.run("set-option", "-w", "-u", "-t", pane, tabOption, ";", "kill-pane", "-t", pane)
	}
	return nil
}
