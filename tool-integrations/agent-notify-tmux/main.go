package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/lassoColombo/agent-notify-tmux/cockpit"
	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/container"
	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/subscribe"
)

func main() {
	// The settings are read by the command that needs them, so
	// `capture-environment` — on the path the agent waits on — never reads the
	// config or stats tmux.
	os.Exit(subscribe.Main(me, subscribe.Commands{
		Render: func(view session.View) error {
			settings, err := Read(me)
			if err != nil {
				return err
			}
			return (&Display{Tmux: settings.Tmux, Glyphs: settings.Glyphs, Logger: me.Logger()}).Render(view)
		},
		// Interpretation asks tmux nothing, so it needs no settings.
		Interpret: func(captured json.RawMessage, _ []session.Ancestor) (any, error) {
			return tmuxserver.Interpret(captured)
		},
		Focus: func(coordinates json.RawMessage, window *container.Window) (container.Outcome, error) {
			settings, err := Read(me)
			if err != nil {
				return container.Failed(container.NotRunning, err.Error()), nil
			}
			return Focus(settings.Tmux, coordinates, window)
		},
		WindowsShowing: func(coordinates json.RawMessage) ([]container.Window, error) {
			settings, err := Read(me)
			if err != nil {
				return nil, err
			}
			return WindowsShowing(settings.Tmux, coordinates)
		},
		Focused: func(coordinates json.RawMessage) (container.Verdict, error) {
			settings, err := Read(me)
			if err != nil {
				return container.Verdict{Answer: container.CannotTell, Detail: err.Error()}, nil
			}
			return Focused(settings.Tmux, coordinates)
		},
		Named: map[string]func([]string) int{
			"cockpit": func(arguments []string) int {
				settings, err := Read(me)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s cockpit: %v\n", Name, err)
					return 1
				}
				return cockpit.Main(arguments, settings.Tmux.Binary, settings.Glyphs, settings.Cockpit)
			},
		},
	}, os.Args[1:]))
}
