package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/subscribe"
	"github.com/lassoColombo/agent-notify/tool"
)

// Name is the config table, `integrations.tmux-cockpit`.
const Name = "tmux-cockpit"

// me answers nothing core calls, which is what keeps core from ever running
// this as a display: it is started from a key, like the picker. WakeOn is
// what the list's own watch of the store asks for.
var me = subscribe.Integration{Name: Name, WakeOn: WhatToWakeFor()}

// WhatToWakeFor is what the list draws from. A test moves one record field at
// a time and fails when the list comes out different for something not named
// here (D-73). `state_since` is the age a row shows and what orders two agents
// in one state; `captured_context` is where the pane is.
func WhatToWakeFor() []string {
	return []string{"kernel", "rank", "state_since", "name", "cwd", "captured_context", "derived_context"}
}

// Settings is `integrations.tmux-cockpit.settings`; a key not declared here
// is refused by name.
type Settings struct {
	// Tmux is where tmux is, when it is not on this process's PATH (D-101).
	Tmux string `yaml:"tmux"`
	// Glyphs is the user's table, keyed on `kernel`, layered over
	// session.DefaultGlyphs.
	Glyphs map[string]string `yaml:"glyphs"`
	// ListWidth is the widest the list makes itself, in columns: it is as
	// wide as its widest line, up to this (D-143).
	ListWidth int `yaml:"list_width"`
	// TabName is the tab's window's name, which the status line shows
	// (D-149).
	TabName string `yaml:"tab_name"`
	// Settle is how long the cursor rests on an agent before its pane comes
	// onto the stage, and a terminal on the tab before anything does (D-149).
	// A pointer, so that absent and 0 are different requests.
	Settle *session.Duration `yaml:"settle"`
	// Colours are the hues the list paints with, by base24 slot, as the
	// picker's are (D-149).
	Colours Colours `yaml:"colors"`
	// Keymap is the list's keys, by action (D-149).
	Keymap Keymap `yaml:"keys"`
}

// Colours is `integrations.tmux-cockpit.settings.colors`: the twelve hues
// the list paints with, by base24 slot, the slot names the picker's. A slot
// is the user's and where it is spent is draw.go's. There are twelve because
// twelve are painted: a slot nothing here spends is refused by name, as in the
// picker, rather than taken and ignored.
type Colours struct {
	Base01 string `yaml:"base01"`
	Base02 string `yaml:"base02"`
	Base03 string `yaml:"base03"`
	Base04 string `yaml:"base04"`
	Base05 string `yaml:"base05"`
	Base08 string `yaml:"base08"`
	Base09 string `yaml:"base09"`
	Base0A string `yaml:"base0A"`
	Base0C string `yaml:"base0C"`
	Base0D string `yaml:"base0D"`
	Base13 string `yaml:"base13"`
	Base14 string `yaml:"base14"`
}

// slot is one line of that table: what it is called, what the user wrote, and
// the variable it sets.
type slot struct {
	key   string
	given string
	into  *string
}

// slots pairs every declared key with the variable it paints, in one place, so
// that the table, the validation and the assignment cannot drift apart.
func (c Colours) slots() []slot {
	return []slot{
		{"base01", c.Base01, &base01},
		{"base02", c.Base02, &base02},
		{"base03", c.Base03, &base03},
		{"base04", c.Base04, &base04},
		{"base05", c.Base05, &base05},
		{"base08", c.Base08, &base08},
		{"base09", c.Base09, &base09},
		{"base0A", c.Base0A, &base0A},
		{"base0C", c.Base0C, &base0C},
		{"base0D", c.Base0D, &base0D},
		{"base13", c.Base13, &base13},
		{"base14", c.Base14, &base14},
	}
}

// paint lays the hues over the defaults. It assigns package variables, which
// one list per process makes safe: it is called once, before the list draws.
func (c Colours) paint() {
	for _, slot := range c.slots() {
		if slot.given != "" {
			*slot.into = strings.ToLower(slot.given)
		}
	}
}

// Keymap is `integrations.tmux-cockpit.settings.keys`: what asks for each of
// the list's actions, keyed on the action, so that a misspelled one is refused
// by name. A value is one key or a list of them, in bubbletea's names
// (`ctrl+j`, `alt+down`, `enter`), and it replaces the default; `[]` leaves the
// action without a key.
type Keymap struct {
	Down   Keys `yaml:"down"`
	Up     Keys `yaml:"up"`
	First  Keys `yaml:"first"`
	Last   Keys `yaml:"last"`
	Choose Keys `yaml:"choose"`
	// Jump is one key per row, the first agent's first: each puts its agent
	// on the stage at once, the focus left on the list (D-150).
	Jump          Keys `yaml:"jump"`
	NextGroup     Keys `yaml:"next_group"`
	PreviousGroup Keys `yaml:"previous_group"`
	GoTo          Keys `yaml:"go_to"`
	Close         Keys `yaml:"close"`
	// Help shows the keys' page, which takes the foot's place (D-150).
	Help Keys `yaml:"help"`
}

// Keys is what asks for one action: `"j"`, or `["j", "down"]`.
type Keys []string

// UnmarshalText is the one-key spelling; a list decodes as the slice it is.
func (k *Keys) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*k = Keys{}
		return nil
	}
	*k = Keys{string(text)}
	return nil
}

// DefaultKeys is what asks for each action when nobody has said otherwise.
// `alt+j` and `alt+k` are what the README's tmux bindings type into the list,
// and `o` what its `Alt Shift o` does. `{` and `}` are vim's paragraphs.
var DefaultKeys = Keymap{
	Down:          Keys{"j", "down", "ctrl+j", "ctrl+n", "alt+j", "alt+down"},
	Up:            Keys{"k", "up", "ctrl+k", "ctrl+p", "alt+k", "alt+up"},
	First:         Keys{"g", "home"},
	Last:          Keys{"G", "end"},
	Choose:        Keys{"enter"},
	Jump:          Keys{"1", "2", "3", "4", "5", "6", "7", "8", "9"},
	NextGroup:     Keys{"}"},
	PreviousGroup: Keys{"{"},
	GoTo:          Keys{"o"},
	Close:         Keys{"q", "ctrl+c"},
	Help:          Keys{"?"},
}

// binding is one row of the keymap: its name in the file, and its keys.
type binding struct {
	action string
	keys   *Keys
}

// bindings pairs every declared action with its keys, in one place, so that
// the table, the defaults and the check cannot drift apart.
func (m *Keymap) bindings() []binding {
	return []binding{
		{"down", &m.Down},
		{"up", &m.Up},
		{"first", &m.First},
		{"last", &m.Last},
		{"choose", &m.Choose},
		{"jump", &m.Jump},
		{"next_group", &m.NextGroup},
		{"previous_group", &m.PreviousGroup},
		{"go_to", &m.GoTo},
		{"close", &m.Close},
		{"help", &m.Help},
	}
}

// keymap is the keys in force. Like the colours, it is set once, before the
// list reads a key or draws its foot.
var keymap = DefaultKeys

// action is the action a key asks for, and "" for none.
func (m Keymap) action(key string) string {
	for _, one := range m.bindings() {
		for _, bound := range *one.keys {
			if bound == key {
				return one.action
			}
		}
	}
	return ""
}

type Resolved struct {
	Binary    string
	Glyphs    session.Palette
	ListWidth int
	TabName   string
	Settle    time.Duration
	Colours   Colours
	Keymap    Keymap
}

const (
	defaultListWidth = 48
	narrowestList    = 20
	defaultTabName   = "agents"
	defaultSettle    = 120 * time.Millisecond
	// quickestSettle is the shortest rest there is: macOS's fastest key
	// repeat is a key every 30ms, and a rest shorter than that swaps every
	// agent a held `j` passes, which is what the rest is for (D-149).
	quickestSettle = 30 * time.Millisecond
)

func settingsKey(key string) string { return "integrations." + Name + ".settings." + key }

func Read(given subscribe.Integration) (Resolved, error) {
	var settings Settings
	if err := given.Settings(&settings); err != nil {
		return Resolved{}, err
	}
	binary, err := tool.Find(settingsKey("tmux"), "tmux", settings.Tmux)
	if err != nil {
		return Resolved{}, err
	}
	width := settings.ListWidth
	switch {
	case width == 0:
		width = defaultListWidth
	case width < narrowestList:
		return Resolved{}, fmt.Errorf("%s is %d, and a list narrower than %d columns shows nothing",
			settingsKey("list_width"), width, narrowestList)
	}

	name := settings.TabName
	switch {
	case name == "":
		name = defaultTabName
	case session.CleanLine(name) != name:
		return Resolved{}, fmt.Errorf("%s = %q is not one line of text, and a window's name is",
			settingsKey("tab_name"), name)
	}

	settle := defaultSettle
	if rest := settings.Settle; rest != nil {
		switch {
		case rest.Unreadable() != "":
			return Resolved{}, fmt.Errorf("%s = %s; write it as 120ms or 1s", settingsKey("settle"), rest)
		case rest.Duration() < quickestSettle:
			return Resolved{}, fmt.Errorf("%s = %s, and a rest shorter than %s swaps every agent a held key passes",
				settingsKey("settle"), rest, quickestSettle)
		}
		settle = rest.Duration()
	}

	for _, slot := range settings.Colours.slots() {
		if slot.given != "" && !isHue(slot.given) {
			return Resolved{}, fmt.Errorf("%s %s = %q is not a colour; write it as #rrggbb",
				settingsKey("colors"), slot.key, slot.given)
		}
	}

	keys, err := rebind(settings.Keymap)
	if err != nil {
		return Resolved{}, err
	}

	return Resolved{
		Binary:    binary,
		Glyphs:    session.NewPalette(session.DefaultGlyphs, settings.Glyphs),
		ListWidth: width,
		TabName:   name,
		Settle:    settle,
		Colours:   settings.Colours,
		Keymap:    keys,
	}, nil
}

// rebind lays the user's keys over the defaults, action by action. A key
// asked to do two things, or the one the tab's hooks type, is refused by
// name, which catches the ordinary mistake: a key moved onto an action while
// the action that had it was left as it was.
func rebind(given Keymap) (Keymap, error) {
	inForce := DefaultKeys
	wanted, into := given.bindings(), inForce.bindings()
	for i := range wanted {
		// Written at all is the ask: `[]` takes the keys away, absent keeps
		// them.
		if *wanted[i].keys != nil {
			*into[i].keys = *wanted[i].keys
		}
	}
	taken := map[string]string{}
	for _, one := range inForce.bindings() {
		for _, key := range *one.keys {
			if key == wake {
				return Keymap{}, fmt.Errorf("%s %s cannot be %s: the tab's hooks type it to wake the list",
					settingsKey("keys"), one.action, key)
			}
			if other, already := taken[key]; already {
				return Keymap{}, fmt.Errorf("%s %s is asked to be both %s and %s",
					settingsKey("keys"), key, other, one.action)
			}
			taken[key] = one.action
		}
	}
	return inForce, nil
}

// isHue is `#rrggbb`, and nothing else: the one spelling lipgloss, tmux's
// styles and the stand-in's escapes all take.
func isHue(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, digit := range value[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", digit) {
			return false
		}
	}
	return true
}
