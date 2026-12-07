package cockpit

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lassoColombo/agent-notify/session"
)

var (
	testGlyphs = session.NewPalette(session.DefaultGlyphs, nil)
	testNow    = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
)

// drawn is the list for these records, as plain text.
func drawn(records []session.Record, w Server, selected string, width, height int) string {
	sections := Sections(Agents(records, socket, w, "%1"))
	return ansi.Strip(Draw(sections, Background(records), selected, testGlyphs, width, height, testNow))
}

// TestEveryFieldTheListReadsIsOneItWakesFor asks the renderer what it reads
// rather than trusting the list of names (D-72, D-73).
func TestEveryFieldTheListReadsIsOneItWakesFor(t *testing.T) {
	w := server(true, theList, theStandIn, at("%5", "@1"))
	inAPane := placed("alpha", session.Working, socket, "%5")
	inTheBackground := unplaced("beta", session.Working)
	for _, base := range []session.Record{inAPane, inTheBackground} {
		base.Detail = "running-bash"
		base.Cwd = "/Users/somebody/projects/agent-notify"

		missing := session.FieldsRenderedButNotWokenFor(base, WhatToWakeFor(), func(record session.Record) string {
			return drawn([]session.Record{record}, w, "%5", 40, 20)
		})
		if len(missing) > 0 {
			t.Errorf("%s: the list comes out different when %v move, and does not ask to be woken for them",
				base.Name, missing)
		}
	}
}

// TestTheBackgroundIsDrawnBelowAndNeverSelected: each session there wears its
// own state, and none is under the cursor, even with nothing else listed
// (D-128).
func TestTheBackgroundIsDrawnBelowAndNeverSelected(t *testing.T) {
	away := unplaced("away", session.BlockedOnYou)
	away.Cwd = "/Users/somebody/projects/payments"
	got := drawn([]session.Record{away, placed("alpha", session.Working, socket, "%5")},
		server(true, theList, at("%5", "@1")), "%5", 40, 20)
	agent, background := strings.Index(got, "alpha"), strings.Index(got, "╌ in background ╌")
	if agent < 0 || background < agent {
		t.Errorf("the background is not a group of its own below the agents:\n%s", got)
	}
	glyph := testGlyphs.For(session.Record{Kernel: session.BlockedOnYou, Rank: session.BlockedOnYou.Rank()})
	if !strings.Contains(got, "\n "+glyph+"   away") {
		t.Errorf("a background row does not say its state and its name, with no key:\n%s", got)
	}

	alone := drawn([]session.Record{away}, server(true, theList), "", 40, 20)
	if strings.Contains(alone, "▸") || strings.Contains(alone, " 1 ") || strings.Contains(alone, "no agents") {
		t.Errorf("with nothing else listed, the background is not drawn as it is, unselected:\n%s", alone)
	}
}

// TestARowIsItsNameAndItsWait, on one line, behind its state's stripe and its
// key: nothing about where it lives or what it said, which `o` and the stage
// are for (D-132, D-150).
func TestARowIsItsNameAndItsWait(t *testing.T) {
	record := placed("alpha", session.BlockedOnYou, socket, "%5")
	record.Cwd = "/Users/somebody/projects/agent-notify"
	record.Message = "Claude needs your permission to use Bash"
	record.StateSince = testNow.Add(-90 * time.Second)
	got := drawn([]session.Record{record}, server(true, theList, at("%5", "@1")), "%5", 40, 20)
	lines := strings.Split(got, "\n")
	glyph := testGlyphs.For(session.Record{Kernel: session.BlockedOnYou, Rank: session.BlockedOnYou.Rank()})
	if !strings.HasPrefix(lines[0], " "+glyph+" 1 alpha") || !strings.HasSuffix(lines[0], " 1m ") || !strings.Contains(lines[len(lines)-1], "? keys") {
		t.Errorf("not one line for the agent, its glyph and its key before its name, and the keys under it:\n%s", got)
	}
	idle := placed("beta", session.Idle, socket, "%6")
	first := strings.Split(drawn([]session.Record{idle}, server(true, theList, at("%6", "@1")), "%6", 40, 20), "\n")[0]
	if !strings.HasPrefix(first, "   1 beta") {
		t.Errorf("a row of a state with no glyph reads %q, and is to keep the glyphs' column", first)
	}
	for _, gone := range []string{"home:1", "agent-notify", "permission", " 1\n"} {
		if strings.Contains(got, gone) {
			t.Errorf("the list says %q, which is no longer its to say:\n%s", gone, got)
		}
	}
	if !strings.Contains(got, "? keys") {
		t.Errorf("the keys are gone:\n%s", got)
	}
}

// TestATurnThatRunsLongIsMarked: the wait of a working agent turns gold
// once it has gone on longer than a turn usually does.
func TestATurnThatRunsLongIsMarked(t *testing.T) {
	waitOf := func(since time.Duration) string {
		record := placed("alpha", session.Working, socket, "%5")
		record.StateSince = testNow.Add(-since)
		sections := Sections(Agents([]session.Record{record}, socket, server(true, theList, at("%5", "@1")), "%1"))
		return Draw(sections, nil, "", testGlyphs, 40, 10, testNow)
	}
	gold := "\x1b[38;2;246;193;119m"
	if strings.Contains(waitOf(session.StuckAfter-time.Minute), gold) {
		t.Error("a turn shorter than the threshold is marked")
	}
	if !strings.Contains(waitOf(session.StuckAfter+time.Minute), gold) {
		t.Error("a turn longer than the threshold is not marked")
	}
}

// TestNoLineIsWiderThanTheList: a row that wraps tears the list in two.
func TestNoLineIsWiderThanTheList(t *testing.T) {
	record := placed(strings.Repeat("a very long name ", 6), session.Working, socket, "%5")
	record.Cwd = "/" + strings.Repeat("deep", 20)
	for _, line := range strings.Split(drawn([]session.Record{record}, server(true, theList, at("%5", "@1")), "%5", 24, 20), "\n") {
		if width := ansi.StringWidth(line); width > 24 {
			t.Errorf("%q is %d cells wide in a list of 24", line, width)
		}
	}
}

// TestANameCannotDrawOutsideItsRow: a name is the agent's to choose, and an
// escape sequence in one is somebody else's bytes on their way to a terminal.
func TestANameCannotDrawOutsideItsRow(t *testing.T) {
	record := placed("al\x1b[2Jpha\nbeta", session.Working, socket, "%5")
	sections := Sections(Agents([]session.Record{record}, socket, server(true, theList, at("%5", "@1")), "%1"))
	got := Draw(sections, nil, "%5", testGlyphs, 40, 20, testNow)
	if strings.Contains(got, "\x1b[2J") || strings.Count(ansi.Strip(got), "\n") != 19 {
		t.Errorf("the name reached the screen as it was written: %q", got)
	}
}

func TestTheCursorStaysOnScreen(t *testing.T) {
	var records []session.Record
	panes := []Pane{theList}
	for i := range 12 {
		id := fmt.Sprintf("%%%d", 10+i)
		record := placed(fmt.Sprintf("agent-%02d", i), session.Working, socket, id)
		record.StateSince = testNow.Add(-time.Duration(i) * time.Minute)
		records = append(records, record)
		panes = append(panes, at(id, "@1"))
	}
	w := server(true, panes...)
	selected := Flatten(Sections(Agents(records, socket, w, "%1")))[11]
	got := drawn(records, w, selected.Pane, 40, 10)
	if lines := strings.Split(got, "\n"); len(lines) != 10 || !strings.Contains(got, "▸ "+selected.Record.Name) {
		t.Errorf("%d lines, and the last agent is selected:\n%s", len(lines), got)
	}
}

func TestAnEmptyListSaysSo(t *testing.T) {
	if got := drawn(nil, server(true, theList), "", 40, 10); !strings.Contains(got, "no agents") {
		t.Errorf("an empty list draws %q", got)
	}
}

func TestTheStandInSaysWhatItWasTold(t *testing.T) {
	frame := Frame(Showing{Title: "alpha\x07\x1b]0;evil\x07", Lines: []string{"alpha is on screen in home", "o goes there"}}, 60, 11)
	if !strings.Contains(frame, "\x1b]2;alpha") || strings.Contains(frame, "\x07\x1b]0;evil") {
		t.Errorf("the title is not the one it was told, cleaned: %q", frame)
	}
	// 26 cells, centred in 60, on the fifth of eleven rows
	if !strings.Contains(frame, "\x1b[5;18H") || !strings.Contains(ansi.Strip(frame), "alpha is on screen in home") {
		t.Errorf("the first line is not in the middle: %q", frame)
	}
	if !strings.Contains(frame, "\x1b[?25l") {
		t.Errorf("an empty pane shows a cursor unless it is told not to: %q", frame)
	}
	narrow := ansi.Strip(Frame(Showing{Lines: []string{"alpha is on screen in home"}}, 10, 3))
	if strings.Contains(narrow, "in home") {
		t.Errorf("a line wider than the pane was not cut: %q", narrow)
	}
}

// TestAGroupIsItsThread: no line between two agents nor between two groups,
// a group's glyph on its first row, and a thread down the others that ends
// on its last (D-150, D-152).
func TestAGroupIsItsThread(t *testing.T) {
	records := []session.Record{
		placed("alpha", session.Working, socket, "%5"),
		placed("beta", session.Working, socket, "%6"),
		placed("delta", session.Working, socket, "%8"),
		placed("gamma", session.Idle, socket, "%7"),
	}
	w := server(true, theList, at("%5", "@1"), at("%6", "@1"), at("%7", "@1"), at("%8", "@1"))
	lines := strings.Split(drawn(records, w, "%5", 40, 40), "\n")
	glyph := testGlyphs.For(session.Record{Kernel: session.Working, Rank: session.Working.Rank()})
	want := []string{" " + glyph + " 1 ", " │ 2 ", " ╰ 3 ", "   4 gamma"}
	for i, start := range want {
		if !strings.HasPrefix(lines[i], start) {
			t.Errorf("line %d is %q, and was to start %q:\n%s", i, lines[i], start, strings.Join(lines, "\n"))
		}
	}
	if first := strings.Join(lines[:3], ""); !strings.Contains(first, "alpha") || !strings.Contains(first, "beta") || !strings.Contains(first, "delta") {
		t.Errorf("the working group is not its first three rows:\n%s", strings.Join(lines, "\n"))
	}
}

// TestTheThreadIsTheStatesColour: the glyph in the colour itself, the thread
// in it dimmed, the selected row on overlay from edge to edge, and nothing
// else on it, the keys at the foot included (D-152).
func TestTheThreadIsTheStatesColour(t *testing.T) {
	records := []session.Record{placed("alpha", session.BlockedOnYou, socket, "%5"), placed("beta", session.BlockedOnYou, socket, "%6")}
	sections := Sections(Agents(records, socket, server(true, theList, at("%5", "@1"), at("%6", "@1")), "%1"))
	lines := strings.Split(Draw(sections, nil, "%5", testGlyphs, 40, 3, testNow), "\n")
	overlay := "48;2;38;35;58m"
	if !strings.HasPrefix(lines[0], "\x1b["+overlay+" ") || !strings.Contains(lines[0], "38;2;235;111;146;"+overlay) ||
		!strings.HasSuffix(lines[0], "\x1b["+overlay+" \x1b[m") {
		t.Errorf("the selected row is not a glyph of love on overlay, margins included: %q", lines[0])
	}
	if !strings.Contains(lines[1], "38;2;133;70;96m╰") || strings.Contains(lines[1], "48;2;") {
		t.Errorf("the second row of the group is not a thread of love, dimmed: %q", lines[1])
	}
	if last := lines[len(lines)-1]; ansi.StringWidth(last) != 40 || strings.Contains(last, "48;2;") {
		t.Errorf("%q is not the keys on the list's ground, across a list of 40", last)
	}
}

// TestTheKeysTakeTwoLinesInANarrowList, rather than being cut, where `help`
// has no key to say instead.
func TestTheKeysTakeTwoLinesInANarrowList(t *testing.T) {
	records := []session.Record{placed("alpha", session.Working, socket, "%5")}
	w := server(true, theList, at("%5", "@1"))
	if foot := strings.Split(drawn(records, w, "%5", 22, 12), "\n"); strings.TrimRight(foot[len(foot)-1], " ") != " ? keys" {
		t.Errorf("the foot is %q, and was to be the key for the rest", foot[len(foot)-1])
	}
	keptAsItWas(t)
	keymap.Help = Keys{}
	wide := strings.Split(drawn(records, w, "%5", 40, 12), "\n")
	if last := wide[len(wide)-1]; !strings.Contains(last, "⏎ type   o go to   q close") {
		t.Errorf("in a list of 40 the keys end it as %q", last)
	}
	narrow := strings.Split(drawn(records, w, "%5", 22, 12), "\n")
	if got := strings.TrimRight(narrow[len(narrow)-2], " ") + "|" + strings.TrimRight(narrow[len(narrow)-1], " "); got != " ⏎ type  o go to| q close" {
		t.Errorf("in a list of 22 the keys end it as %q", got)
	}
}

// TestTheListIsAsWideAsItsWidestLine: at the width it asks for, no name is
// cut, and it asks for no more (D-143).
func TestTheListIsAsWideAsItsWidestLine(t *testing.T) {
	w := server(true, theList, at("%5", "@1"), at("%6", "@1"))
	short := []session.Record{placed("ab", session.Working, socket, "%5")}
	long := append(short, placed("a-rather-long-agent-name", session.Idle, socket, "%6"))
	away := append(long, unplaced("an-even-longer-background-name", session.Working))
	for _, one := range []struct {
		name    string
		records []session.Record
		want    int
	}{
		{"nothing", nil, lipgloss.Width(empty)},
		{"a short name", short, narrowestList},
		{"a long name", long, 6 + len("a-rather-long-agent-name") + 1 + widestWait},
		{"a long name in the background", away, 6 + len("an-even-longer-background-name") + 1 + widestWait},
	} {
		sections := Sections(Agents(one.records, socket, w, "%1"))
		got := Width(sections, Background(one.records), testGlyphs)
		if got != one.want {
			t.Errorf("%s: Width = %d, want %d", one.name, got, one.want)
		}
		if drawn := drawn(one.records, w, "%5", got, 20); strings.Contains(drawn, "…") {
			t.Errorf("%s: at the width it asks for, a name is cut:\n%s", one.name, drawn)
		}
	}
}

// TestTheStripIsAMarkPerAgentAndTheSelectedName, each mark with a cell to
// spill into and one more before the next, on one line as wide as it asks,
// the background left off; the selected mark and any that needs you in the
// state's colour, the others dimmed (D-150, D-153).
func TestTheStripIsAMarkPerAgentAndTheSelectedName(t *testing.T) {
	records := []session.Record{
		placed("alpha", session.BlockedOnYou, socket, "%5"),
		placed("beta", session.Working, socket, "%6"),
		placed("gamma", session.Idle, socket, "%7"),
		unplaced("away", session.Working),
	}
	w := server(true, theList, at("%5", "@1"), at("%6", "@1"), at("%7", "@1"))
	sections := Sections(Agents(records, socket, w, "%1"))
	mark := func(kernel session.Kernel) string {
		return testGlyphs.For(session.Record{Kernel: kernel, Rank: kernel.Rank()})
	}
	width := StripWidth(sections, "%6", testGlyphs)
	got := Strip(sections, "%6", testGlyphs, width)
	if plain := ansi.Strip(got); plain != " "+mark(session.BlockedOnYou)+"  "+mark(session.Working)+"  ·  beta" ||
		ansi.StringWidth(got) != width-1 || strings.Contains(got, "\n") {
		t.Errorf("the strip is %q in %d columns", plain, width)
	}
	if narrow := ansi.Strip(Strip(sections, "%6", testGlyphs, 6)); narrow != " "+mark(session.BlockedOnYou)+"  "+mark(session.Working)+" " {
		t.Errorf("in 6 columns the strip is %q, and was to leave the name out", narrow)
	}
	for what, hue := range map[string]string{
		"the agent that needs you": "38;2;235;111;146m",
		"the selected agent":       "38;2;96;159;187m",
		"the idle one, dimmed":     "38;2;85;82;106m",
	} {
		if !strings.Contains(got, hue) {
			t.Errorf("%s is not in %s: %q", what, hue, got)
		}
	}
}

// TestTheKeysPageSaysEveryActionWithAKey, in the size it asks for.
func TestTheKeysPageSaysEveryActionWithAKey(t *testing.T) {
	keptAsItWas(t)
	keymap.GoTo = Keys{}
	got := ansi.Strip(Help(HelpWidth(), HelpHeight()))
	lines := strings.Split(got, "\n")
	if len(lines) != HelpHeight() || !strings.Contains(got, "1-9 onto the stage") || !strings.Contains(got, "?   back") ||
		strings.Contains(got, "go to") {
		t.Errorf("the keys' page reads:\n%s", got)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) >= HelpWidth() || strings.Contains(line, "…") {
			t.Errorf("%q does not fit in %d columns", line, HelpWidth())
		}
	}
}
