package main

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/subscribe"
)

// The list is the tab's floating pane, the tab's only program and the only part
// of it that decides anything: which agent the cursor is on, and so which
// pane the stage should show. It never acts on what it remembers. Every time
// something may have moved it looks at the server, and what it does comes
// from what it saw.

const (
	// lookEvery is how often the list looks at the server with nothing to
	// prompt it. It is told of what matters as it happens: the store by the
	// store, a terminal coming to the tab or to a borrowed pane's window by
	// the tab's hooks, which type a key into this pane. This is for whatever no hook announces — a pane
	// closed, the hooks themselves wiped by a configuration that sets one
	// whole — and nothing waits on it to send an agent home, which the
	// server does (R22).
	lookEvery = 5 * time.Second
	// drawEvery is how often the ages in the rows move.
	drawEvery = time.Second
)

// The list's messages: a new view of the store, the two clocks, a terminal
// having rested on the tab, the cursor having rested, the server as it was
// found, and a stand-in that could not be drawn.
type (
	storeMsg   session.View
	tickMsg    time.Time
	dueMsg     time.Time
	arrivedMsg int
	settledMsg int
	lookedMsg  struct {
		world  World
		err    error
		desire Desire
	}
	undrawnMsg struct{}
)

type list struct {
	tab    Tab
	glyphs session.Palette
	// name is the tab's, `tab_name`, which the list's pane takes as its title.
	name string
	// settle is how long the cursor rests on an agent before its pane is
	// brought to the stage, so that going down a list of six does not swap,
	// and resize, six agents; and how long a terminal rests on the tab
	// before anything is, so that passing through it on the way to another
	// window does not either. It is `settle` in the settings (D-149).
	settle time.Duration

	records  []session.Record
	world    World
	sections []Section
	agents   []Agent
	// background is drawn below the agents and never selected (D-128).
	background []session.Record

	// selected is the pane under the cursor, by id rather than by index, so
	// that the cursor stays on an agent while the list reorders around it.
	selected string
	// staged is the pane asked onto the stage: the selected one, once the
	// cursor has rested on it.
	staged string
	// moves counts the cursor's moves, so that only the last one's rest
	// stages anything; arrivals, the same for a terminal coming to the tab.
	moves, arrivals int
	// help is the keys' page shown in place of the agents, until the next
	// key (D-150).
	help bool
	// drawn is the stand-in as it was last drawn on the stage, so that it is
	// drawn again only to say something else. Forgotten whenever it is seen
	// away from the stage, where its size is another's.
	drawn string

	// One look at the server at a time. What is asked for while one runs is
	// done after it: `next` if it was more than a look, another look if not.
	busy, again bool
	next        func(Desire) (World, error)

	width, height int
}

func runList() error {
	settings, err := Read(me)
	if err != nil {
		return err
	}
	socket, self, err := here()
	if err != nil {
		return err
	}
	logger := me.Logger()
	tmux := Tmux{Binary: settings.Binary, Socket: socket}

	settings.Colours.paint()
	keymap = settings.Keymap
	program := tea.NewProgram(&list{
		tab:    Tab{Tmux: tmux, List: self, Logger: logger, ListWidth: settings.ListWidth, Focus: me.Focus},
		glyphs: settings.Glyphs,
		name:   settings.TabName,
		settle: settings.Settle,
	})

	// `open` wrote the first two as it made the pane. Written again for a
	// list somebody started by hand, in a window that then becomes the tab.
	// And the list's pane wears the list's ground, focused or not (D-143),
	// in a border that is foam while the focus is on it and muted while it
	// is on the stage, so that Alt Tab shows where it went (D-147).
	if _, err := tmux.run("set-option", "-p", "-t", self, roleOption, roleList, ";",
		"set-option", "-w", "-t", self, tabOption, "1", ";",
		"set-option", "-p", "-t", self, "window-style", "bg="+base01, ";",
		"set-option", "-p", "-t", self, "window-active-style", "bg="+base01, ";",
		"set-option", "-p", "-t", self, "pane-border-style", "fg="+base03, ";",
		"set-option", "-p", "-t", self, "pane-active-border-style", "fg="+base0C); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		err := subscribe.Run(ctx, me, func(view session.View) error {
			program.Send(storeMsg(view))
			return nil
		})
		if err != nil {
			logger.Warn("cannot watch the store", "problem", err.Error())
			program.Send(tea.Quit())
		}
	}()

	_, err = program.Run()
	// However the list ended, nothing stays borrowed. And if it ended in a
	// way that never gets here, the tab's own hook does the same.
	if closing := Close(tmux, logger); err == nil {
		err = closing
	}
	return err
}

func (l *list) Init() tea.Cmd { return tea.Batch(l.look(), tick(), due()) }

func tick() tea.Cmd {
	return tea.Tick(drawEvery, func(at time.Time) tea.Msg { return tickMsg(at) })
}

func due() tea.Cmd {
	return tea.Tick(lookEvery, func(at time.Time) tea.Msg { return dueMsg(at) })
}

func (l *list) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case storeMsg:
		l.records = msg.Sessions
		return l, l.look()
	case tickMsg:
		return l, tick()
	case dueMsg:
		return l, tea.Batch(l.look(), due())
	case tea.FocusMsg, tea.BlurMsg:
		// the focus moved between the list and the stage, or came to the
		// terminal
		return l, l.woken()
	case arrivedMsg:
		if int(msg) != l.arrivals {
			return l, nil
		}
		return l, l.look()
	case undrawnMsg:
		l.drawn = ""
	case settledMsg:
		if int(msg) != l.moves {
			return l, nil
		}
		l.stage(l.selected)
		return l, l.look()
	case lookedMsg:
		return l, l.looked(msg)
	case tea.WindowSizeMsg:
		// The list was resized, by the tab or by somebody: it looks once it
		// has rested, and is put back to its own size (D-146).
		l.width, l.height = msg.Width, msg.Height
		return l, l.woken()
	case tea.KeyPressMsg:
		return l, l.key(msg.String())
	}
	return l, nil
}

// woken is something having moved in the server: a terminal came to the tab,
// or to the window of the pane on the stage, or the tab's panes changed. The
// list looks once it has rested.
func (l *list) woken() tea.Cmd {
	l.arrivals++
	arrivals := l.arrivals
	return tea.Tick(l.settle, func(time.Time) tea.Msg { return arrivedMsg(arrivals) })
}

// wake is wakeKey as the list reads it.
const wake = "f12"

// key is what a key asks for: wake is the hooks', and every other key is
// the keymap's, whose rebind keeps them apart (D-149).
func (l *list) key(key string) tea.Cmd {
	if key == wake {
		// typed by the tab's hooks, and by anybody who wants a look now
		return l.woken()
	}
	action := keymap.action(key)
	if !l.help {
		return l.act(action, key)
	}
	// Any key takes the keys' page away, and the list asks for its own size
	// again; the page's own key does nothing else, and every other does what
	// it does besides.
	l.help = false
	if action == "help" {
		return l.look()
	}
	return tea.Batch(l.look(), l.act(action, key))
}

// act is what an action does, `key` being the one that asked for it.
func (l *list) act(action, key string) tea.Cmd {
	switch action {
	case "down":
		return l.moveTo(l.index() + 1)
	case "up":
		return l.moveTo(l.index() - 1)
	case "first":
		return l.moveTo(0)
	case "last":
		return l.moveTo(len(l.agents) - 1)
	case "choose":
		// Onto the stage, with the list left open, where Alt Tab closes it;
		// and what is selected is asked for now, rested or not.
		l.staged = l.selected
		return l.ask(l.tab.Enter)
	case "go_to":
		// To where the agent lives, leaving the tab behind.
		for _, agent := range l.agents {
			if agent.Pane == l.selected {
				key := agent.Record.Key.String()
				return l.ask(func(Desire) (World, error) { return l.tab.GoTo(key) })
			}
		}
	case "jump":
		// Onto the stage at once, without the rest, and the focus left here
		// to jump again (D-150). A rest still running stages nothing.
		if n := slices.Index(keymap.Jump, key); n < len(l.agents) {
			l.selected = l.agents[n].Pane
			l.moves++
			l.stage(l.selected)
			return l.look()
		}
	case "next_group":
		if to := l.group(true); to >= 0 {
			return l.moveTo(to)
		}
	case "previous_group":
		if to := l.group(false); to >= 0 {
			return l.moveTo(to)
		}
	case "help":
		l.help = true
		return l.look()
	case "close":
		return tea.Quit
	}
	return nil
}

// group is where the group keys take the cursor, as vim's paragraphs do:
// forward, to the first agent of the next group; back, to the first of its
// own, or of the one before when it is there already. -1 is nowhere to go.
func (l *list) group(forward bool) int {
	at, first, before := l.index(), 0, -1
	for _, section := range l.sections {
		next := first + len(section.Agents)
		if at < next {
			switch {
			case forward && next < len(l.agents):
				return next
			case forward:
				return -1
			case at > first:
				return first
			}
			return before
		}
		before, first = first, next
	}
	return -1
}

func (l *list) index() int {
	for i, agent := range l.agents {
		if agent.Pane == l.selected {
			return i
		}
	}
	return -1
}

func (l *list) moveTo(i int) tea.Cmd {
	if len(l.agents) == 0 {
		return nil
	}
	return l.pick(l.agents[max(0, min(i, len(l.agents)-1))].Pane)
}

// pick puts the cursor on a pane, which reaches the stage once the cursor has
// rested there.
func (l *list) pick(pane string) tea.Cmd {
	if pane == l.selected {
		return nil
	}
	l.selected = pane
	l.moves++
	moves := l.moves
	return tea.Tick(l.settle, func(time.Time) tea.Msg { return settledMsg(moves) })
}

// stage asks a pane onto the stage.
func (l *list) stage(pane string) { l.staged = pane }

// desire is what the list asks of the tab now: the pane the cursor rested on,
// and the size of what it shows.
func (l *list) desire() Desire {
	desire := Desire{Staged: l.staged}
	switch {
	case l.strip():
		desire.Strip = true
		desire.Width, desire.Height = StripWidth(l.sections, l.selected, l.glyphs), 1
	case l.help:
		desire.Width, desire.Height = HelpWidth(), HelpHeight()
	default:
		desire.Width = min(Width(l.sections, l.background, l.glyphs), l.tab.ListWidth)
		desire.Height = Height(l.sections, l.background, desire.Width)
	}
	return desire
}

// strip is whether the list is its strip: one line while somebody is on the
// stage, which they are typing into rather than choosing (D-150). A list
// with no agent has nothing to put on one, and says so as it is.
func (l *list) strip() bool {
	return len(l.agents) > 0 && l.world.StageFocused(l.tab.List)
}

// look is one look at the server, and whatever it takes to make the tab show
// what is wanted.
func (l *list) look() tea.Cmd { return l.ask(nil) }

// ask runs `act` — a look, when nil — if nothing is running, and after what
// is running otherwise.
func (l *list) ask(act func(Desire) (World, error)) tea.Cmd {
	if l.busy {
		if act != nil {
			l.next = act
		}
		l.again = true
		return nil
	}
	if act == nil {
		act = l.tab.Reconcile
	}
	l.busy = true
	desire := l.desire()
	return func() tea.Msg {
		world, err := act(desire)
		return lookedMsg{world: world, err: err, desire: desire}
	}
}

// looked takes in the server as it was found, and looks again if something
// was asked for meanwhile or the list now wants something else.
func (l *list) looked(msg lookedMsg) tea.Cmd {
	l.busy = false
	var moved tea.Cmd
	if msg.err != nil {
		l.tab.Logger.Warn("cannot read the tmux server", "problem", msg.err.Error())
	} else {
		l.world = msg.world
		moved = tea.Batch(l.rebuild(), l.show())
		// The keys' page is for the list, and goes with the focus.
		l.help = l.help && !l.strip()
	}
	next, again := l.next, l.again
	l.next, l.again = nil, false
	if next != nil || again || l.desire() != msg.desire {
		return tea.Batch(moved, l.ask(next))
	}
	return moved
}

// rebuild regroups the list from the records and the server as last seen. The
// cursor keeps its agent if it is still there, and otherwise takes the one now
// in its place; except while somebody is on the stage, when nothing moves: the
// pane they are typing into stays under their hands, even if its agent has
// just ended, until they come back to the list.
func (l *list) rebuild() tea.Cmd {
	before := l.index()
	l.sections = Sections(Agents(l.records, l.tab.Tmux.Socket, l.world, l.tab.List))
	l.agents = Flatten(l.sections)
	l.background = Background(l.records)
	if l.index() >= 0 {
		return nil
	}
	if _, there := l.world.Panes[l.selected]; there && l.world.StageFocused(l.tab.List) {
		return nil
	}
	if len(l.agents) == 0 {
		l.selected, l.staged = "", ""
		return nil
	}
	first := l.selected == ""
	rested := l.pick(l.agents[max(0, min(before, len(l.agents)-1))].Pane)
	if first {
		// nothing is on the stage to keep there meanwhile
		l.stage(l.selected)
	}
	return rested
}

// show draws the stand-in, when it is on the stage and has something else to
// say: that there is no agent, or why the one selected is not here. Holding a
// place it is drawn for nobody.
func (l *list) show() tea.Cmd {
	tab := l.world.Panes[l.tab.List].Window
	standIns := l.world.StandIns(tab)
	if len(standIns) == 0 {
		return nil
	}
	standIn := standIns[0]
	if standIn.Window != tab {
		l.drawn = ""
		return nil
	}
	showing := Showing{Title: nobody}
	switch {
	case len(l.agents) == 0:
		showing.Lines = []string{"no agents in this tmux server"}
	case l.world.OnScreenAtHome(l.staged, tab):
		// Nothing is taken from under a terminal that is looking at it.
		name := l.nameOf(l.staged, "this agent")
		showing = Showing{Title: name, Lines: []string{
			name + " is on screen in " + l.world.Where(l.staged), "o goes there",
		}}
	}
	// Otherwise an agent is on its way here, and anything said would only
	// flash.
	frame := Frame(showing, standIn.Width, standIn.Height)
	if drawn := standIn.ID + frame; drawn != l.drawn {
		l.drawn = drawn
		return func() tea.Msg {
			if err := l.tab.Tmux.paint(standIn.ID, frame); err != nil {
				l.tab.Logger.Warn("tmux refused", "why", "the stand-in "+standIn.ID+" is drawn", "problem", err.Error())
				return undrawnMsg{}
			}
			return nil
		}
	}
	return nil
}

func (l *list) nameOf(pane, otherwise string) string {
	for _, agent := range l.agents {
		if agent.Pane == pane {
			return session.CleanLine(agent.Record.DisplayName())
		}
	}
	return otherwise
}

func (l *list) View() tea.View {
	var drawn string
	switch {
	case l.strip():
		drawn = Strip(l.sections, l.selected, l.glyphs, l.width)
	case l.help:
		drawn = Help(l.width, l.height)
	default:
		drawn = Draw(l.sections, l.background, l.selected, l.glyphs, l.width, l.height, time.Now())
	}
	view := tea.NewView(drawn)
	view.AltScreen = true
	// The focus arriving here is somebody arriving at the tab.
	view.ReportFocus = true
	view.WindowTitle = l.name
	return view
}
