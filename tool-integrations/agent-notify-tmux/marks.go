package main

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
	"github.com/lassoColombo/agent-notify/session"
)

// The three options this program writes. They go on panes, and only on a
// pane holding a live agent. Nothing is written on a window: what a window
// shows is looped out of its panes by tmux as it draws (`#{P:…}`), and pane
// options go wherever the pane goes, so a mark is never left behind on a
// window an agent was moved out of (D-126). An option shows nowhere until a
// format names it, which is the tmux configuration's half (README).
const (
	stateOption = "@agent-notify-state"
	glyphOption = "@agent-notify-glyph"
	nameOption  = "@agent-notify-name"
)

var options = [3]string{stateOption, glyphOption, nameOption}

// Mark is what one pane says, one field per option; empty is unset.
type Mark struct {
	State, Glyph, Name string
}

// values is the fields in the order of `options`.
func (m Mark) values() [3]string { return [3]string{m.State, m.Glyph, m.Name} }

// Command is one tmux command, as data rather than as an effect.
type Command struct {
	Args []string
	Why  string
}

// Plan is what one server's panes should say, minus what they say now. It is
// pure: it reads the options as they were found rather than remembering what
// it last wrote, so it is right after a restart, and it never plans a write
// that would change nothing (R22).
//
// A pane is an agent's when a live record captured it, in this server, and
// of two records claiming one pane the more urgent is the one shown
// (tmuxserver.Agents).
//
// A pane that carries our options and is nobody's is one of ours left over —
// an agent that ended, a record that is gone — and is given back by unsetting
// them. Nobody else writes them, so there is nothing to recover but that.
//
// Every write says `-q`: a pane that closes between the look and the write
// is then passed over, rather than stopping every command after it, which is
// what tmux does with a command it refuses [measured on 3.8].
func Plan(socket string, records []session.Record, server Server, glyphs session.Palette) []Command {
	want := map[string]Mark{}
	for _, agent := range tmuxserver.Agents(records, socket, server.PID) {
		if _, exists := server.Panes[agent.Pane]; !exists {
			// The pane is gone and the session is not. Whether a session is
			// alive is core's to decide, from the agent's process; a display
			// that concluded anything from a pane would disagree with it (R4).
			continue
		}
		want[agent.Pane] = Mark{
			State: string(agent.Record.Kernel),
			Glyph: glyphs.For(agent.Record),
			Name:  agent.Record.DisplayName(),
		}
	}

	panes := make([]string, 0, len(server.Panes))
	for pane := range server.Panes {
		panes = append(panes, pane)
	}
	slices.SortFunc(panes, func(a, b string) int { return number(a) - number(b) })

	var commands []Command
	for _, pane := range panes {
		is, should := server.Panes[pane].values(), want[pane].values()
		for i, option := range options {
			switch {
			case should[i] == is[i]:
			case should[i] == "":
				commands = append(commands, Command{
					Args: []string{"set-option", "-q", "-p", "-u", "-t", pane, option},
					Why:  fmt.Sprintf("%s holds no live agent", pane),
				})
			default:
				commands = append(commands, Command{
					Args: []string{"set-option", "-q", "-p", "-t", pane, option, tmuxserver.Argument(should[i])},
					Why:  fmt.Sprintf("%s holds %s, %s", pane, want[pane].Name, want[pane].State),
				})
			}
		}
	}
	return commands
}

// chain joins commands into one invocation.
func chain(commands []Command) []string {
	var args []string
	for i, command := range commands {
		if i > 0 {
			args = append(args, ";")
		}
		args = append(args, command.Args...)
	}
	return args
}

// number orders pane ids by their number, so that %10 comes after %9.
func number(pane string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(pane, "%"))
	return n
}

// Group sorts records into the tmux servers they live in, so that each one is
// read and written once however many agents it holds.
func Group(records []session.Record) map[string][]session.Record {
	grouped := map[string][]session.Record{}
	for _, record := range records {
		if place, found := tmuxserver.PlaceOf(record); found {
			grouped[place.Socket] = append(grouped[place.Socket], record)
		}
	}
	return grouped
}

// Display is the render function and what it needs.
type Display struct {
	Tmux   Tmux
	Glyphs session.Palette
	Logger *slog.Logger
}

// Render is called with the current state, never with a transition (R22).
// Every server is painted, and the render fails if one that is running could
// not be: core then hands this view over again at its next sweep, and the
// marks do not stay wrong until something else moves (D-130).
func (d *Display) Render(view session.View) error {
	var failed []error
	for socket, records := range Group(view.Sessions) {
		if err := d.paint(socket, records); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// paint is one server: one look, and every write it plans in one invocation.
// A server that is not running — and an ended agent's record may name one
// for a while — has nothing to paint, and is not a failure.
func (d *Display) paint(socket string, records []session.Record) error {
	server, err := d.Tmux.Look(socket)
	if err == nil {
		commands := Plan(socket, records, server, d.Glyphs)
		if len(commands) == 0 {
			return nil
		}
		if err = d.Tmux.Do(socket, chain(commands)); err == nil {
			for _, command := range commands {
				d.Logger.Debug("painted", "socket", socket, "what", command.Why)
			}
			return nil
		}
	}
	if errors.Is(err, tmuxserver.ErrNotThere) {
		d.Logger.Debug("skipped a tmux server", "socket", socket, "why", err.Error())
		return nil
	}
	return err
}
