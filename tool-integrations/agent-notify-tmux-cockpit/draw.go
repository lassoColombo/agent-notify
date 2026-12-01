package main

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/lassoColombo/agent-notify/session"
)

// This file is pure: the list as text.

// Rosé Pine, as the picker draws it: the four state hues mark a state and
// nothing else, names are the neutral ramp so they read the same whatever the
// agent is doing, and the selected row sits on overlay with a bright rose bar.
// The list's ground is surface, a step above the stage's, so that it reads as
// a panel of its own over the agent's screen (D-143, D-146).
var (
	base01 = lipgloss.Color(surface)   // surface — the list's ground
	base02 = lipgloss.Color("#26233a") // overlay — the selected row, the keys' band
	base03 = lipgloss.Color(muted)     // muted — the background, the keys
	base04 = lipgloss.Color("#8c88a6") // subtle — where, age
	base05 = lipgloss.Color("#e0def4") // text — names
	base08 = lipgloss.Color("#eb6f92") // love — needs you
	base09 = lipgloss.Color("#f6c177") // gold — broke, and a turn gone on too long
	base0C = lipgloss.Color(foam)      // foam — finished a turn
	base13 = lipgloss.Color("#fff0ee") // bright rose — the pointer
	base14 = lipgloss.Color("#609fbb") // bright pine — working
)

var hues = map[session.Kernel]lipgloss.Style{
	session.BlockedOnYou:  lipgloss.NewStyle().Foreground(base08),
	session.Broke:         lipgloss.NewStyle().Foreground(base09),
	session.FinishedATurn: lipgloss.NewStyle().Foreground(base0C),
	session.Working:       lipgloss.NewStyle().Foreground(base14),
	session.Idle:          lipgloss.NewStyle().Foreground(base04),
}

// hueOf is a state's colour. One this build has never heard of is drawn
// subtle rather than not at all (R8).
func hueOf(kernel session.Kernel) lipgloss.Style {
	if hue, known := hues[kernel]; known {
		return hue
	}
	return lipgloss.NewStyle().Foreground(base04)
}

// surface is the list's ground. tmux paints it, as the style of the list's
// pane, so that every cell has it, the empty ones too. muted and foam are its
// border without the focus and with it.
const (
	surface = "#1f1d2e"
	muted   = "#6e6a86"
	foam    = "#9ccfd8"
)

// empty is the whole list when there is nothing to list.
const empty = " no agents in this tmux server"

// backgroundTitle heads the sessions with no pane to borrow (D-128).
const backgroundTitle = "in background"

// widestWait is the widest a wait is drawn: session.Ago's "59m", or "now".
const widestWait = 3

// Draw is the list, and holds only what decides where you look next (D-132):
// per state a header in its colour, then one line per agent, its name and how
// long it has been so; below them the sessions in the background, each
// wearing its own state's glyph since no header says it (D-128). Where an
// agent lives, its directory and what it said are not here: `o` goes where it
// lives, and the stage is the agent's own screen. A group's rows are packed
// under its header and a line is left between two groups (D-145), scrolled to
// keep the cursor on screen, with the keys on a band at the foot (D-143).
func Draw(sections []Section, background []session.Record, selected string, glyphs session.Palette, width, height int, now time.Time) string {
	width, height = max(width, narrowestList), max(height, 3)
	if len(sections) == 0 && len(background) == 0 {
		return lipgloss.NewStyle().Foreground(base04).Render(empty)
	}

	var lines []string
	cursor := 0
	for i, section := range sections {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, header(heading(section, glyphs), hueOf(section.Kernel), width))
		for _, agent := range section.Agents {
			if agent.Pane == selected {
				cursor = len(lines)
			}
			lines = append(lines, row(agent.Record, agent.Pane == selected, "", width, now))
		}
	}
	if len(background) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, header(backgroundTitle, lipgloss.NewStyle().Foreground(base03), width))
		for _, record := range background {
			mark := "  "
			if glyph := glyphs.For(session.Record{Kernel: record.Kernel, Rank: record.Rank}); glyph != "" {
				mark = hueOf(record.Kernel).Render(glyph) + " "
			}
			lines = append(lines, row(record, false, mark, width, now))
		}
	}

	foot := footer(width)
	room := height - len(foot)
	top := max(0, min(cursor+2-room, len(lines)-room))
	shown := make([]string, room)
	copy(shown, lines[top:min(len(lines), top+room)])
	return strings.Join(append(shown, foot...), "\n")
}

// heading is a group's title. It wears the state's own glyph, which is the
// kernel's: a detail's would say one agent's state for the whole group.
func heading(section Section, glyphs session.Palette) string {
	if glyph := glyphs.For(session.Record{Kernel: section.Kernel, Rank: section.Agents[0].Record.Rank}); glyph != "" {
		return glyph + " " + section.Title
	}
	return section.Title
}

// header is a group's title in its colour, on a band of that colour across
// the list.
func header(title string, hue lipgloss.Style, width int) string {
	return hue.Bold(true).Background(tinted(hue.GetForeground())).Width(width).Render(" " + fit(title, width-1))
}

// tinted is a colour a sixth of the way from the list's ground.
func tinted(hue color.Color) color.Color {
	r, g, b, _ := hue.RGBA()
	gr, gg, gb, _ := base01.RGBA()
	mix := func(hue, ground uint32) uint8 { return uint8((hue + 5*ground) / 6 >> 8) }
	return color.RGBA{R: mix(r, gr), G: mix(g, gg), B: mix(b, gb), A: 0xff}
}

// footer is the list's last lines, a band holding what it takes besides
// moving, right under the rows: on one line where the list is wide enough,
// else on two (D-147).
func footer(width int) []string {
	band := lipgloss.NewStyle().Background(base02)
	key, does := band.Foreground(base04), band.Foreground(base03)
	pair := func(k, what string) string { return key.Render(k) + does.Render(" "+what) }
	lead := does.Render(" ")
	lines := []string{lead + pair("⏎", "type") + does.Render("   ") + pair("o", "go to") + does.Render("   ") + pair("q", "close")}
	if lipgloss.Width(lines[0]) > width {
		lines = []string{lead + pair("⏎", "type") + does.Render("  ") + pair("o", "go to"), lead + pair("q", "close")}
	}
	for i, line := range lines {
		lines[i] = line + band.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(line))))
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
	for _, section := range sections {
		widest = max(widest, 1+lipgloss.Width(heading(section, glyphs)))
		for _, agent := range section.Agents {
			widest = max(widest, 2+lipgloss.Width(session.CleanLine(agent.Record.DisplayName()))+1+widestWait)
		}
	}
	if len(background) > 0 {
		widest = max(widest, 1+lipgloss.Width(backgroundTitle))
	}
	for _, record := range background {
		widest = max(widest, 2+2+lipgloss.Width(session.CleanLine(record.DisplayName()))+1+widestWait)
	}
	return widest
}

// Height is how tall the list asks to be at this width: every line Draw
// draws, the keys at its foot included, which take one more line in a list
// too narrow for them on one (D-146).
func Height(sections []Section, background []session.Record, width int) int {
	if len(sections) == 0 && len(background) == 0 {
		return 1
	}
	lines := 0
	for _, section := range sections {
		// its header, its rows, and the line before the next group
		lines += 1 + len(section.Agents) + 1
	}
	if len(background) > 0 {
		lines += 1 + len(background) + 1
	}
	return lines - 1 + len(footer(max(width, narrowestList)))
}

// row is one session on one line: a bar if it is selected, its name after
// `mark`, and how long it has been in its state at the far edge. Only the
// wait carries a colour, and only when it says something: bold for an agent
// waiting on you, gold for a turn that has run too long. A row with a mark
// is a background one, and its name is dimmed: there is no pane to borrow.
func row(record session.Record, selected bool, mark string, width int, now time.Time) string {
	bar, base := "  ", lipgloss.NewStyle()
	if selected {
		bar = lipgloss.NewStyle().Foreground(base13).Background(base02).Render("▌ ")
		base = base.Background(base02)
	}
	elapsed := record.Elapsed(now)
	age := session.Ago(elapsed)
	wait := base.Foreground(base04)
	switch {
	case record.Kernel == session.BlockedOnYou:
		wait = base.Foreground(base05).Bold(true)
	case record.Kernel == session.Working && elapsed >= session.StuckAfter:
		wait = base.Foreground(base09)
	}
	ink := base05
	if mark != "" {
		ink = base04
	}
	room := max(width-2-lipgloss.Width(mark)-lipgloss.Width(age)-1, 1)
	name := base.Foreground(ink).Bold(selected).Width(room).Render(fit(record.DisplayName(), room))
	return bar + mark + name + wait.Render(" "+age)
}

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
