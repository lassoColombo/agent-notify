package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/subscribe"
)

// readWith writes a config file and reads it back the way the program does,
// through core's own locating of the file, under a root of its own so that
// nothing in a test can reach the real one (D-69). A file that names no tmux
// finds the one on PATH, so these skip without tmux.
func readWith(t *testing.T, body string) (Resolved, error) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skipf("no tmux here: %v", err)
	}
	given := subscribe.Integration{Name: Name, Root: t.TempDir()}
	path, err := given.ConfigFile()
	if err != nil {
		t.Fatalf("ConfigFile: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return Read(given)
}

// keptAsItWas puts the hues and the keys back when the test ends: paint and
// the list assign package variables, which one list per process makes safe in
// the program and not in a test binary.
func keptAsItWas(t *testing.T) {
	t.Helper()
	was := map[*string]string{}
	for _, slot := range (Colours{}).slots() {
		was[slot.into] = *slot.into
	}
	keys := keymap
	t.Cleanup(func() {
		for into, hue := range was {
			*into = hue
		}
		keymap = keys
	})
}

func TestNoOpinionIsTheDefaults(t *testing.T) {
	got, err := readWith(t, "")
	if err != nil {
		t.Fatalf("an empty file is not a mistake: %v", err)
	}
	if got.TabName != "agents" || got.Settle != 120*time.Millisecond || got.ListWidth != 48 {
		t.Errorf("tab_name %q, settle %s, list_width %d; the defaults are agents, 120ms and 48",
			got.TabName, got.Settle, got.ListWidth)
	}
	for i, one := range got.Keymap.bindings() {
		if want := DefaultKeys.bindings()[i]; !slices.Equal(*one.keys, *want.keys) {
			t.Errorf("%s is %v with nothing said, and was %v", one.action, *one.keys, *want.keys)
		}
	}
	if got.Colours != (Colours{}) {
		t.Errorf("no colour was given and %+v came back", got.Colours)
	}
}

func TestATableIsRead(t *testing.T) {
	got, err := readWith(t, `
integrations:
  tmux-cockpit:
    settings:
      tab_name: cockpit
      settle: 250ms
      colors:
        base01: "#0A0B0C"
        base08: "#070809"
      keys:
        down: n
        choose: [enter, space]
        close: []
`)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.TabName != "cockpit" || got.Settle != 250*time.Millisecond {
		t.Errorf("tab_name %q, settle %s", got.TabName, got.Settle)
	}
	if got.Colours.Base01 != "#0A0B0C" || got.Colours.Base08 != "#070809" {
		t.Errorf("the colours came back as %+v", got.Colours)
	}
	if !slices.Equal(got.Keymap.Down, Keys{"n"}) || !slices.Equal(got.Keymap.Choose, Keys{"enter", "space"}) ||
		len(got.Keymap.Close) != 0 || !slices.Equal(got.Keymap.Up, DefaultKeys.Up) {
		t.Errorf("the keys came back as %+v", got.Keymap)
	}
}

// TestAMistakeIsRefusedByName: whatever is wrong is said with the key it is
// under, since the list cannot open on a configuration it cannot use.
func TestAMistakeIsRefusedByName(t *testing.T) {
	for _, one := range []struct{ name, settings, says string }{
		{"a duration with no unit", "settle: 200", "settings.settle"},
		{"a rest no key repeat outlasts", "settle: 10ms", "settings.settle"},
		{"a colour by name", "colors: { base08: red }", "base08"},
		{"a slot the list does not paint", `colors: { base0A: "#000000" }`, "base0A"},
		{"an action that is not one", "keys: { stage: s }", "stage"},
		{"one key for two actions", "keys: { go_to: q }", "q is asked to be both"},
		{"the key the hooks type", "keys: { first: f12 }", "f12"},
		{"a name of two lines", `tab_name: "a\nb"`, "settings.tab_name"},
	} {
		t.Run(one.name, func(t *testing.T) {
			_, err := readWith(t, "integrations:\n  tmux-cockpit:\n    settings:\n      "+one.settings+"\n")
			if err == nil || !strings.Contains(err.Error(), one.says) {
				t.Errorf("Read said %v, and was to say %q", err, one.says)
			}
		})
	}
}

// TestAHueIsSpentEverywhereItIsUsed: the rows, the stand-in, and the hues
// tmux paints the list's pane in all come from one table.
func TestAHueIsSpentEverywhereItIsUsed(t *testing.T) {
	keptAsItWas(t)
	Colours{Base04: "#0A0B0C", Base08: "#070809"}.paint()
	if base08 != "#070809" || base04 != "#0a0b0c" {
		t.Fatalf("painted base08 %s, base04 %s", base08, base04)
	}
	records := []session.Record{placed("alpha", session.BlockedOnYou, socket, "%5")}
	sections := Sections(Agents(records, socket, world(true, theList, at("%5", "@1")), "%1"))
	if got := Draw(sections, nil, "%5", testGlyphs, 40, 10, testNow); !strings.Contains(got, "48;2;7;8;9") {
		t.Errorf("a row that needs you is not on a stripe of the new base08:\n%q", got)
	}
	if got := Frame(Showing{Lines: []string{"first", "second"}}, 40, 10); !strings.Contains(got, "\x1b[38;2;10;11;12m") {
		t.Errorf("the stand-in's second line is not in the new base04:\n%q", got)
	}
}

// TestTheFootSaysTheKeysInForce: the first of `help`'s, or, where it has none,
// the first of each other action's, leaving out an action with none.
func TestTheFootSaysTheKeysInForce(t *testing.T) {
	keptAsItWas(t)
	keymap.Help = Keys{"h", "?"}
	if foot := footer(40); len(foot) != 1 || strings.TrimRight(ansi.Strip(foot[0]), " ") != " h keys" {
		t.Errorf("the foot reads %q", foot)
	}
	keymap.Choose, keymap.GoTo, keymap.Close, keymap.Help = Keys{"space"}, Keys{"ctrl+o", "o"}, Keys{}, Keys{}
	foot := footer(40)
	if len(foot) != 1 || strings.TrimRight(ansi.Strip(foot[0]), " ") != " space type   ctrl+o go to" {
		t.Errorf("the foot reads %q", foot)
	}
	keymap.Close = Keys{"a-key-name-longer-than-the-list-is"}
	for _, line := range footer(narrowestList) {
		if lipgloss.Width(line) != narrowestList {
			t.Errorf("%q is not a band across a list of %d", ansi.Strip(line), narrowestList)
		}
	}
}

// TestTheListDoesWhatItsKeysAsk: a key rebound moves the cursor, and the one
// it replaced no longer does.
func TestTheListDoesWhatItsKeysAsk(t *testing.T) {
	keptAsItWas(t)
	keymap.Down = Keys{"n"}
	w := world(true, theList, theStandIn, at("%5", "@1"), at("%6", "@1"))
	l := aList(w, placed("a", session.Working, socket, "%5"), placed("b", session.Idle, socket, "%6"))
	l.key("j")
	if l.index() != 0 {
		t.Fatalf("j moved the cursor to %d after it was taken off down", l.index())
	}
	l.key("n")
	if l.index() != 1 {
		t.Errorf("n is down and the cursor is at %d", l.index())
	}
}
