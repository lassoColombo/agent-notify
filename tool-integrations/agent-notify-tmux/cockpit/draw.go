package cockpit

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lassoColombo/agent-notify/session"
)

// This file is pure: the list as text.

// Rosé Pine, as the picker draws it: the four state hues mark a state and
// nothing else, names are the neutral ramp so they read the same whatever the
// agent is doing, and the selected row sits on overlay with its key in bright
// rose. Around them the palette's other two take their usual parts (D-151):
// iris for what does something, the jump keys and the keys' page, and rose
// for what is in front, the key at the foot. The list's ground and border
// are the user's own, those of every pane of theirs (D-151, D-152), and
// surface is what a state's colour is dimmed toward. Each is the user's to
// change, by its slot (D-149): `#rrggbb`.
var (
	base01 = "#1f1d2e" // surface — what a state's colour is dimmed toward
	base02 = "#26233a" // overlay — the selected row
	base03 = "#6e6a86" // muted — the background's rule
	base04 = "#8c88a6" // subtle — waits, idle, what a key does
	base05 = "#e0def4" // text — names
	base08 = "#eb6f92" // love — needs you
	base09 = "#f6c177" // gold — broke, and a turn gone on too long
	base0A = "#ebbcba" // rose — the key at the foot
	base0C = "#9ccfd8" // foam — finished a turn
	base0D = "#c4a7e7" // iris — the jump keys, the keys on the keys' page
	base13 = "#fff0ee" // bright rose — the selected row's key
	base14 = "#609fbb" // bright pine — working
)

// hueOf is a state's colour. One this build has never heard of is drawn
// subtle rather than not at all (R8).
func hueOf(kernel session.Kernel) string {
	switch kernel {
	case session.BlockedOnYou:
		return base08
	case session.Broke:
		return base09
	case session.FinishedATurn:
		return base0C
	case session.Working:
		return base14
	}
	return base04
}

// tinted is a state's colour halfway to surface: a thread, or a mark on the
// strip, that says the state more quietly than the glyph (D-152, D-153).
func tinted(hue string) color.Color {
	r, g, b, _ := lipgloss.Color(hue).RGBA()
	gr, gg, gb, _ := lipgloss.Color(base01).RGBA()
	mix := func(hue, ground uint32) uint8 { return uint8((hue + ground) / 2 >> 8) }
	return color.RGBA{R: mix(r, gr), G: mix(g, gg), B: mix(b, gb), A: 0xff}
}

// stateGlyph is the glyph of a record's state, which is the kernel's: a
// detail's would say one agent's state for its whole group.
func stateGlyph(glyphs session.Palette, record session.Record) string {
	return glyphs.For(session.Record{Kernel: record.Kernel, Rank: record.Rank})
}

// empty is the whole list when there is nothing to list.
const empty = " no agents in this tmux server"

// backgroundTitle names the sessions with no pane to borrow (D-128).
const backgroundTitle = "in background"

// widestWait is the widest a wait is drawn: session.Ago's "59m", or "now".
const widestWait = 3

// Draw is the list, and holds only what decides where you look next (D-132):
// one line per agent, its name and how long it has been so, behind its
// state's glyph on the group's first row and a thread of the state's colour
// on the others (D-152), and the key that jumps to it (D-150); below them,
// under a rule that names them, the sessions in the background, each
// wearing its own state's glyph and no key, since none can be chosen
// (D-128). Where an agent lives, its directory and what it said are not
// here: `o` goes where it lives, and the stage is the agent's own screen.
// Every line has a cell of margin at either end (D-152). Scrolled to keep
// the cursor on screen, with the keys at the foot (D-143).
func Draw(sections []Section, background []session.Record, selected string, glyphs session.Palette, width, height int, now time.Time) string {
	width, height = max(width, narrowestList), max(height, 3)
	if len(sections) == 0 && len(background) == 0 {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(base04)).Render(empty)
	}

	stripe, label := stripeWidth(sections, background, glyphs), labelWidth(len(Flatten(sections)))
	var lines []string
	cursor, n := 0, 0
	for _, section := range sections {
		for i, agent := range section.Agents {
			chosen := agent.Pane == selected
			if chosen {
				cursor = len(lines)
			}
			lead := thread(section, i, glyphs, stripe, chosen) + jumpKey(n, label, chosen)
			lines = append(lines, row(agent.Record, chosen, lead, base05, width, now))
			n++
		}
	}
	if len(background) > 0 {
		lines = append(lines, rule(width))
		for _, record := range background {
			mark := lipgloss.NewStyle().Foreground(lipgloss.Color(hueOf(record.Kernel))).Render(padded(stateGlyph(glyphs, record), stripe))
			lines = append(lines, row(record, false, mark+strings.Repeat(" ", label+1), base04, width, now))
		}
	}

	foot := footer(width)
	room := height - len(foot)
	top := max(0, min(cursor+2-room, len(lines)-room))
	shown := make([]string, room)
	copy(shown, lines[top:min(len(lines), top+room)])
	return strings.Join(append(shown, foot...), "\n")
}

// thread is the i-th row's place in its group (D-152): the state's glyph in
// its colour on the first, and on the others a thread of that colour,
// dimmed, which ends on the last. A group of one is its glyph.
func thread(section Section, i int, glyphs session.Palette, stripe int, selected bool) string {
	hue := hueOf(section.Kernel)
	mark, style := stateGlyph(glyphs, section.Agents[0].Record), lipgloss.NewStyle().Foreground(lipgloss.Color(hue))
	switch {
	case i == 0:
	case i == len(section.Agents)-1:
		mark, style = "╰", style.Foreground(tinted(hue))
	default:
		mark, style = "│", style.Foreground(tinted(hue))
	}
	if selected {
		style = style.Background(lipgloss.Color(base02))
	}
	return style.Render(padded(mark, stripe))
}

// padded is text with spaces after it, to `width` cells.
func padded(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}

// stripeWidth is the column of glyphs and threads: as wide as the widest
// glyph, which a user may have made two cells, and a cell more, which a Nerd
// Font glyph counted as one is drawn over [seen in Ghostty] (D-151).
func stripeWidth(sections []Section, background []session.Record, glyphs session.Palette) int {
	widest := 1
	for _, section := range sections {
		widest = max(widest, lipgloss.Width(stateGlyph(glyphs, section.Agents[0].Record)))
	}
	for _, record := range background {
		widest = max(widest, lipgloss.Width(stateGlyph(glyphs, record)))
	}
	return widest + 1
}

// labelWidth is the column of jump keys for `agents` rows: as wide as the
// widest key it shows, and one cell when it shows none, for the selected
// row's pointer.
func labelWidth(agents int) int {
	widest := 1
	for _, key := range keymap.Jump[:min(agents, len(keymap.Jump))] {
		widest = max(widest, lipgloss.Width(key))
	}
	return widest
}

// jumpKey is the n-th agent's key for `jump` and a space, in iris and bright
// rose on the selected row; which wears a pointer where it has no key.
func jumpKey(n, width int, selected bool) string {
	text, around := "", lipgloss.NewStyle()
	key := lipgloss.NewStyle().Foreground(lipgloss.Color(base0D))
	if n < len(keymap.Jump) {
		text = keymap.Jump[n]
	}
	if selected {
		around = around.Background(lipgloss.Color(base02))
		key = key.Foreground(lipgloss.Color(base13)).Background(lipgloss.Color(base02)).Bold(true)
		if text == "" {
			text = "▸"
		}
	}
	return key.Render(padded(text, width)) + around.Render(" ")
}

// rule heads the sessions in the background: a dashed line that names them,
// inside the margin.
func rule(width int) string {
	title := "╌ " + fit(backgroundTitle, width-6) + " "
	return " " + lipgloss.NewStyle().Foreground(lipgloss.Color(base03)).Render(title+strings.Repeat("╌", max(0, width-2-lipgloss.Width(title)))) + " "
}

// keyName is a key as the list shows it.
func keyName(key string) string {
	if key == "enter" {
		return "⏎"
	}
	return key
}

// footer is the list's last lines, right under the rows and on the list's
// ground, which leaves overlay to the selected row (D-152): the key that
// shows the rest, where there is one (D-150). Where `help` has been left
// without a key, what the list takes besides moving instead: each action by
// the first of its keys in force, and none for an action left without one
// (D-149), on one line where the list is wide enough, else packed onto as few
// as it takes (D-147). A key too long for any line is cut.
func footer(width int) []string {
	key, does := lipgloss.NewStyle().Foreground(lipgloss.Color(base0A)), lipgloss.NewStyle().Foreground(lipgloss.Color(base04))
	lead := " "
	var lines []string
	if len(keymap.Help) > 0 {
		lines = []string{lead + key.Render(keyName(keymap.Help[0])) + does.Render(" keys")}
	} else {
		var pairs []string
		for _, one := range []struct {
			keys Keys
			what string
		}{{keymap.Choose, "type"}, {keymap.GoTo, "go to"}, {keymap.Close, "close"}} {
			if len(one.keys) > 0 {
				pairs = append(pairs, key.Render(keyName(one.keys[0]))+does.Render(" "+one.what))
			}
		}
		if len(pairs) == 0 {
			return nil
		}
		lines = []string{lead + strings.Join(pairs, "   ")}
		if lipgloss.Width(lines[0]) > width {
			lines = []string{lead + pairs[0]}
			for _, pair := range pairs[1:] {
				last := &lines[len(lines)-1]
				if joined := *last + "  " + pair; lipgloss.Width(joined) <= width {
					*last = joined
				} else {
					lines = append(lines, lead+pair)
				}
			}
		}
	}
	for i, line := range lines {
		lines[i] = padded(ansi.Truncate(line, width, "…"), width)
	}
	return lines
}

// Width is how wide the list asks to be: as wide as its widest line, so that
// it covers no more of the stage than it has to (D-143, D-146). A wait is
// counted at its widest, so the width moves when a name does and not as the
// clock does.
func Width(sections []Section, background []session.Record, glyphs session.Palette) int {
	widest := narrowestList
	if len(sections) == 0 && len(background) == 0 {
		return max(widest, lipgloss.Width(empty))
	}
	// the margins, the glyphs, the keys and a space
	lead := 2 + stripeWidth(sections, background, glyphs) + labelWidth(len(Flatten(sections))) + 1
	for _, agent := range Flatten(sections) {
		widest = max(widest, lead+lipgloss.Width(session.CleanLine(agent.Record.DisplayName()))+1+widestWait)
	}
	if len(background) > 0 {
		widest = max(widest, 2+lipgloss.Width("╌ "+backgroundTitle+" ")+1)
	}
	for _, record := range background {
		widest = max(widest, lead+lipgloss.Width(session.CleanLine(record.DisplayName()))+1+widestWait)
	}
	return widest
}

// Height is how tall the list asks to be at this width: every line Draw
// draws, the keys at its foot included, which take more lines in a list too
// narrow for them on one (D-146).
func Height(sections []Section, background []session.Record, width int) int {
	if len(sections) == 0 && len(background) == 0 {
		return 1
	}
	lines := len(Flatten(sections))
	if len(background) > 0 {
		lines += 1 + len(background)
	}
	return lines + len(footer(max(width, narrowestList)))
}

// row is one session on one line, between the margins: `lead` (a thread and
// a key, or a glyph), its name in `ink`, and how long it has been in its
// state at the far edge. Only the wait carries a colour, and only when it
// says something: bold for an agent waiting on you, gold for a turn that
// has run too long. The selected row is on overlay from edge to edge, which
// is all that marks it besides its key (D-152).
func row(record session.Record, selected bool, lead, ink string, width int, now time.Time) string {
	base := lipgloss.NewStyle()
	if selected {
		base = base.Background(lipgloss.Color(base02))
	}
	elapsed := record.Elapsed(now)
	age := session.Ago(elapsed)
	wait := base.Foreground(lipgloss.Color(base04))
	switch {
	case record.Kernel == session.BlockedOnYou:
		wait = base.Foreground(lipgloss.Color(base05)).Bold(true)
	case record.Kernel == session.Working && elapsed >= session.StuckAfter:
		wait = base.Foreground(lipgloss.Color(base09))
	}
	room := max(width-2-lipgloss.Width(lead)-lipgloss.Width(age)-1, 1)
	name := base.Foreground(lipgloss.Color(ink)).Width(room).Render(fit(record.DisplayName(), room))
	return base.Render(" ") + lead + name + wait.Render(" "+age) + base.Render(" ")
}

// Strip is the list while somebody is on the stage (D-150): one line inside
// the margins, a mark per agent with a cell for it to spill into and one
// between it and the next, then the selected agent's name (D-153). The
// selected agent's mark is in its state's colour, and so is any that needs
// you; the others are their colour dimmed, as a group's thread is. The
// background has no place on it, since none of it can be chosen. `width` 0
// is as wide as it asks.
func Strip(sections []Section, selected string, glyphs session.Palette, width int) string {
	if width <= 0 {
		width = StripWidth(sections, selected, glyphs)
	}
	var marks []string
	name := ""
	for _, agent := range Flatten(sections) {
		hue := hueOf(agent.Record.Kernel)
		mark := lipgloss.NewStyle().Foreground(tinted(hue))
		if agent.Pane == selected || agent.Record.Kernel == session.BlockedOnYou {
			mark = mark.Foreground(lipgloss.Color(hue))
		}
		if agent.Pane == selected {
			name = agent.Record.DisplayName()
		}
		marks = append(marks, mark.Render(stripMark(glyphs, agent.Record))+" ")
	}
	line := " " + strings.Join(marks, " ")
	if room := width - lipgloss.Width(line) - 2; name != "" && room > 0 {
		line += " " + lipgloss.NewStyle().Foreground(lipgloss.Color(base05)).Render(fit(name, room))
	}
	return ansi.Truncate(line, width, "")
}

// stripMark is an agent's mark on the strip: its state's glyph, or a dot for
// a state that has none, so that every agent is one.
func stripMark(glyphs session.Palette, record session.Record) string {
	if glyph := stateGlyph(glyphs, record); glyph != "" {
		return glyph
	}
	return "·"
}

// StripWidth is how wide the strip asks to be: a mark and its cell per
// agent, a cell between two marks, the selected one's name after a cell,
// and the margins.
func StripWidth(sections []Section, selected string, glyphs session.Palette) int {
	agents := Flatten(sections)
	width := 2 + max(len(agents)-1, 0)
	for _, agent := range agents {
		width += lipgloss.Width(stripMark(glyphs, agent.Record)) + 1
		if agent.Pane == selected {
			width += 1 + lipgloss.Width(session.CleanLine(agent.Record.DisplayName()))
		}
	}
	return width
}

// says is what each action does, as the keys' page puts it.
var says = map[string]string{
	"down": "down", "up": "up", "first": "first", "last": "last",
	"choose": "type", "jump": "onto the stage", "next_group": "next group", "previous_group": "group before",
	"go_to": "go to", "close": "close", "help": "back",
}

// helpLines are the keys' page (D-150): each action by the first of its keys
// in force, `jump` by its first and last, and none for an action left
// without one.
func helpLines() [][2]string {
	var lines [][2]string
	for _, one := range keymap.bindings() {
		keys := *one.keys
		if len(keys) == 0 {
			continue
		}
		shown := keyName(keys[0])
		if one.action == "jump" && len(keys) > 1 {
			shown += "-" + keyName(keys[len(keys)-1])
		}
		lines = append(lines, [2]string{shown, says[one.action]})
	}
	return lines
}

// Help is the keys' page, which the list shows in place of the agents until
// the next key.
func Help(width, height int) string {
	lines, keys := helpLines(), helpKeysWidth()
	key, does := lipgloss.NewStyle().Foreground(lipgloss.Color(base0D)), lipgloss.NewStyle().Foreground(lipgloss.Color(base04))
	var drawn []string
	for _, line := range lines[:min(len(lines), max(height, 1))] {
		drawn = append(drawn, ansi.Truncate(" "+key.Render(padded(line[0], keys))+does.Render(" "+line[1]), max(width, 1), "…"))
	}
	return strings.Join(drawn, "\n")
}

func helpKeysWidth() int {
	widest := 0
	for _, line := range helpLines() {
		widest = max(widest, lipgloss.Width(line[0]))
	}
	return widest
}

// HelpWidth and HelpHeight are how big the keys' page asks to be.
func HelpWidth() int {
	widest := 0
	for _, line := range helpLines() {
		widest = max(widest, lipgloss.Width(line[1]))
	}
	return 1 + helpKeysWidth() + 1 + widest + 1
}

func HelpHeight() int { return max(len(helpLines()), 1) }

// fit makes text one clean line of at most `width` cells, cut with an
// ellipsis. A name is an agent's to choose, so it is cleaned before it is
// drawn (§A15); and lipgloss wraps rather than truncates, and a row that
// wraps tears the list in two.
func fit(text string, width int) string {
	text = session.CleanLine(text)
	if width <= 0 || lipgloss.Width(text) <= width {
		return text
	}
	var kept []rune
	for _, r := range text {
		if lipgloss.Width(string(append(kept, r)))+1 > width {
			break
		}
		kept = append(kept, r)
	}
	return string(kept) + "…"
}
