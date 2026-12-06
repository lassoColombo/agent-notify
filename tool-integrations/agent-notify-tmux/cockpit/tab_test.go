package cockpit

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// These run against a real tmux, for the reason agent-notify-tmux's do:
// everything this program knows about tmux is a fact about a program — that a
// swap keeps both layouts, that an agent outlives the window it was borrowed
// from — and a fake tmux would only ever confirm what this file already
// believes.
//
// Each test gets a server of its own on a socket of its own, started with no
// configuration file, so nothing here can touch, or be shaped by, the
// developer's own tmux. They skip themselves where there is no tmux.

var quiet = slog.New(slog.DiscardHandler)

// idle is what every pane of a test runs, the tab's list included: a test is
// about where panes are, not about what is in them.
var idle = []string{"sleep", "600"}

// aServer starts a private server and returns it. The directory is made by
// hand rather than by t.TempDir, because a unix socket path is limited to
// about a hundred bytes and t.TempDir's are longer than that on macOS.
func aServer(t *testing.T) Tmux {
	t.Helper()
	binary, err := exec.LookPath("tmux")
	if err != nil {
		t.Skipf("no tmux here: %v", err)
	}
	directory, err := os.MkdirTemp("", "an-tab-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	tmux := Tmux{Binary: binary, Socket: filepath.Join(directory, "s")}
	t.Cleanup(func() {
		_, _ = bare(tmux, "kill-server")
		_ = os.RemoveAll(directory)
	})
	if out, err := bare(tmux, "new-session", "-d", "-s", "home", "-x", "160", "-y", "40", "sleep", "600"); err != nil {
		t.Skipf("cannot start a tmux server (%v): %s", err, out)
	}
	return tmux
}

// bare runs tmux the way a person would set a server up: with no
// configuration, and without this process's own $TMUX, so that a suite run
// from inside tmux never reaches the developer's server by accident.
func bare(tmux Tmux, arguments ...string) (string, error) {
	command := exec.Command(tmux.Binary, append([]string{"-u", "-f", "/dev/null", "-S", tmux.Socket}, arguments...)...)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "TMUX") {
			command.Env = append(command.Env, variable)
		}
	}
	out, err := command.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func must(t *testing.T, tmux Tmux, arguments ...string) string {
	t.Helper()
	out, err := bare(tmux, arguments...)
	if err != nil {
		t.Fatalf("tmux %s: %v: %s", strings.Join(arguments, " "), err, out)
	}
	return out
}

// viewer attaches a real client to a session and returns its name: a pane of
// a second server running `tmux attach` to the first is an attached client
// like any other. The second server is returned too: its pane is the client's
// terminal, and what is typed into it is typed in that terminal.
func viewer(t *testing.T, tmux Tmux, session string) (string, Tmux) {
	t.Helper()
	before := len(strings.Fields(must(t, tmux, "list-clients", "-F", "#{client_name}")))
	directory, err := os.MkdirTemp("", "an-tab-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	host := Tmux{Binary: tmux.Binary, Socket: filepath.Join(directory, "h")}
	t.Cleanup(func() {
		_, _ = bare(host, "kill-server")
		_ = os.RemoveAll(directory)
	})
	must(t, host, "new-session", "-d", "-x", "160", "-y", "40",
		"env -u TMUX "+tmux.Binary+" -u -f /dev/null -S "+tmux.Socket+" attach -t '="+session+"'")
	deadline := time.Now().Add(15 * time.Second)
	for {
		// newest first, so the one just attached
		names, err := bare(tmux, "list-clients", "-O", "creation", "-r", "-F", "#{client_name}")
		if clients := strings.Fields(names); err == nil && len(clients) > before {
			return clients[0], host
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing ever attached to the server")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// scene is a server somebody is looking at, with the tab open in front of
// them: session home holds a window of two panes, the first of them agent a,
// and a window that is all agent b.
type scene struct {
	tmux     Tmux
	tab      Tab
	client   string
	terminal Tmux
	a, b     string
}

func aScene(t *testing.T) scene {
	t.Helper()
	tmux := aServer(t)
	s := scene{tmux: tmux}
	s.a = must(t, tmux, "display-message", "-p", "-t", "home", "#{pane_id}")
	must(t, tmux, "split-window", "-h", "-d", "-t", s.a, "sleep", "600")
	s.b = must(t, tmux, "new-window", "-d", "-t", "home:", "-P", "-F", "#{pane_id}", "sleep", "600")
	s.client, s.terminal = viewer(t, tmux, "home")
	if err := Open(tmux, s.client, "agents", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	list, found := s.see(t).List()
	if !found {
		t.Fatal("the tab was opened and has no list")
	}
	s.tab = Tab{Tmux: tmux, List: list.ID, ListWidth: 30, Logger: quiet}
	return s
}

func (s scene) see(t *testing.T) Server {
	t.Helper()
	server, err := s.tmux.Observe()
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	return server
}

// show asks for a pane on the stage and returns the server as it then is.
func (s scene) show(t *testing.T, desire Desire) Server {
	t.Helper()
	if _, err := s.tab.Reconcile(desire); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	return s.see(t)
}

// shape is a window as geometry and focus, whichever panes fill it: one line
// per cell, its place, its size and whether it is the active one.
func (s scene) shape(t *testing.T, window string) string {
	t.Helper()
	cells := strings.Split(must(t, s.tmux, "list-panes", "-t", window, "-F",
		"#{pane_left},#{pane_top} #{pane_width}x#{pane_height} active=#{pane_active} zoomed=#{window_zoomed_flag}"), "\n")
	slices.Sort(cells)
	return strings.Join(cells, "\n")
}

func (s scene) tabWindow(t *testing.T) string {
	t.Helper()
	return s.see(t).Panes[s.tab.List].Window
}

func TestOpeningMakesTheTabAndPutsItInFront(t *testing.T) {
	s := aScene(t)
	server := s.see(t)
	if !server.Visible(s.tab.List) {
		t.Fatal("the tab was opened and nobody is looking at it")
	}
	if got := server.Where(s.tab.List); !strings.HasPrefix(got, "home:") {
		t.Errorf("the tab is at %q, and was to be linked into the session it was asked from", got)
	}
	if must(t, s.tmux, "display-message", "-p", "-t", s.tab.List, "#{"+tabOption+"}") != "1" {
		t.Errorf("the tab's window does not say it is the tab")
	}
}

// TestOpeningWhereUnattachedSessionsAreDestroyed: the tab lives in a session
// nobody attaches to, which a server set to destroy those would destroy the
// moment it was made.
func TestOpeningWhereUnattachedSessionsAreDestroyed(t *testing.T) {
	tmux := aServer(t)
	client, _ := viewer(t, tmux, "home")
	// After somebody is attached: set first, it destroys the only session.
	must(t, tmux, "set-option", "-g", "destroy-unattached", "on")
	if err := Open(tmux, client, "agents", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if out, err := bare(tmux, "has-session", "-t", "="+tabSession); err != nil {
		t.Errorf("the tab's session is gone: %s", out)
	}
}

// TestOpeningOnTheTabGoesBack, and opening again comes back to the same tab
// rather than making a second.
func TestOpeningOnTheTabGoesBack(t *testing.T) {
	s := aScene(t)
	before := s.tabWindow(t)
	if err := Open(s.tmux, s.client, "agents", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if s.see(t).Visible(s.tab.List) {
		t.Fatal("the key pressed on the tab did not leave it")
	}
	if err := Open(s.tmux, s.client, "agents", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	server := s.see(t)
	lists := 0
	for _, pane := range server.Panes {
		if pane.Role == roleList {
			lists++
		}
	}
	if lists != 1 || !server.Visible(s.tab.List) || s.tabWindow(t) != before {
		t.Errorf("%d lists, visible = %v", lists, server.Visible(s.tab.List))
	}
}

// TestTheWindowAnAgentLivesInKeepsItsShape is the reason the stage swaps
// rather than moves: with a stand-in where the agent was, the window is the
// same cells, the same sizes and the same active pane, before, during and
// after.
func TestTheWindowAnAgentLivesInKeepsItsShape(t *testing.T) {
	s := aScene(t)
	home := must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{window_id}")
	before := s.shape(t, home)

	server := s.show(t, Desire{Staged: s.a})
	if server.Panes[s.a].Window != s.tabWindow(t) {
		t.Fatalf("%s was asked onto the stage and is in %s", s.a, server.Panes[s.a].Window)
	}
	if got := server.Panes[s.a]; !server.holding(got.StandIn) || server.Panes[got.StandIn].Window != home {
		t.Errorf("the borrowed pane says %+v", got)
	}
	if during := s.shape(t, home); during != before {
		t.Errorf("the window changed shape while its agent was away:\n%s\nwas\n%s", during, before)
	}
	if got := server.Where(s.a); got != "home:0" {
		t.Errorf("a borrowed pane is said to be at %q", got)
	}

	server = s.show(t, Desire{})
	if server.Panes[s.a].Window != home || len(server.Borrowed()) != 0 {
		t.Fatalf("%s was not given back: %+v", s.a, server.Panes[s.a])
	}
	if after := s.shape(t, home); after != before {
		t.Errorf("the window changed shape:\n%s\nwas\n%s", after, before)
	}
}

func TestAZoomedWindowStaysZoomed(t *testing.T) {
	s := aScene(t)
	home := must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{window_id}")
	must(t, s.tmux, "resize-pane", "-Z", "-t", s.a)
	before := s.shape(t, home)
	s.show(t, Desire{Staged: s.a})
	if during := s.shape(t, home); during != before {
		t.Errorf("borrowing its zoomed pane changed the window:\n%s\nwas\n%s", during, before)
	}
	s.show(t, Desire{})
	if after := s.shape(t, home); after != before {
		t.Errorf("giving it back changed the window:\n%s\nwas\n%s", after, before)
	}
}

// TestAZoomedStageHidesTheListAsAgentsComeAndGo: tmux's zoom on the stage
// hides the floating list, and a swap that says -Z keeps a zoomed window
// zoomed on the cell it was zoomed on, so the list stays hidden whoever comes
// onto the stage or goes home, and is not resized or moved meanwhile. The
// zoom fires the tab's layout hook, which finds the hidden list there and
// wakes it, rather than closing the tab for want of one.
func TestAZoomedStageHidesTheListAsAgentsComeAndGo(t *testing.T) {
	s := aScene(t)
	tab := s.tabWindow(t)
	s.show(t, Desire{Staged: s.a})
	open := s.shape(t, tab)
	woken := func() int {
		t.Helper()
		return strings.Count(must(t, s.tmux, "capture-pane", "-p", "-J", "-t", s.tab.List), "^[[24~")
	}
	before := woken()
	must(t, s.tmux, "resize-pane", "-Z", "-t", s.a)
	closed := s.shape(t, tab)
	if !strings.Contains(closed, "zoomed=1") || closed == open {
		t.Fatalf("the stage was zoomed and the tab is\n%s", closed)
	}
	if got := woken(); got <= before {
		t.Error("the list was closed and was not woken")
	}

	for _, staged := range []string{s.b, "", s.a} {
		server := s.show(t, Desire{Staged: staged, Width: 24, Height: 8})
		if got := s.shape(t, tab); got != closed {
			t.Errorf("with %q asked onto the stage the tab is\n%s\nand was closed as\n%s", staged, got, closed)
		}
		stage, found := server.Stage(s.tab.List)
		if !found || (staged != "" && stage != staged) || !server.StageFocused(s.tab.List) {
			t.Errorf("with %q asked onto the stage it holds %q (found = %v)", staged, stage, found)
		}
	}

	must(t, s.tmux, "select-pane", "-t", s.tab.List)
	if got := s.shape(t, tab); got != open {
		t.Errorf("the list was opened again and the tab is\n%s\nand was\n%s", got, open)
	}
}

// TestTheListIsFloatingInTheTopRightCorner at the size it asks, up to the
// widest it is let be, with somebody on the stage too, whose agent it does
// not resize; put back there when somebody moves it, or when the tab grows,
// which leaves a floating pane where it was; and left as it is on a zoomed
// tab, which hides it (D-146). Resized by hand, it is put back to the size
// it asks (D-154).
func TestTheListIsFloatingInTheTopRightCorner(t *testing.T) {
	s := aScene(t)
	tab := s.tabWindow(t)
	place := func() string {
		t.Helper()
		return must(t, s.tmux, "display-message", "-p", "-t", s.tab.List,
			"#{pane_floating_flag} #{pane_left},#{pane_top} #{pane_width}x#{pane_height}")
	}
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 8})
	if got := place(); got != "1 135,1 24x8" {
		t.Errorf("the list asked for 24 by 8 in a tab of 160 and is %s", got)
	}
	s.show(t, Desire{Staged: s.a, Width: 50, Height: 8})
	if got := place(); got != "1 129,1 30x8" {
		t.Errorf("the list asked for 50 columns, is let be 30, and is %s", got)
	}

	must(t, s.tmux, "select-pane", "-t", s.a)
	stage := must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{pane_width}x#{pane_height}")
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 12})
	if got := place(); got != "1 135,1 24x12" {
		t.Errorf("with somebody on the stage, the list asked for 24 by 12 and is %s", got)
	}
	if got := must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{pane_width}x#{pane_height}"); got != stage {
		t.Errorf("the agent on the stage is %s, and was %s before the list was resized", got, stage)
	}

	must(t, s.tmux, "move-pane", "-t", s.tab.List, "-X", "10", "-Y", "10")
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 12})
	if got := place(); got != "1 135,1 24x12" {
		t.Errorf("moved by hand, the list is %s", got)
	}
	must(t, s.tmux, "resize-window", "-t", tab, "-x", "200")
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 12})
	if got := place(); got != "1 175,1 24x12" {
		t.Errorf("the tab grew to 200 columns, and the list is %s", got)
	}

	must(t, s.tmux, "resize-pane", "-t", s.tab.List, "-x", "52", "-y", "22")
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 12})
	if got := place(); got != "1 175,1 24x12" {
		t.Errorf("resized by hand to 50 by 20, and asking for 24 by 12, the list is %s", got)
	}

	must(t, s.tmux, "resize-pane", "-Z", "-t", s.a)
	zoomed := s.shape(t, tab)
	s.show(t, Desire{Staged: s.a, Width: 30, Height: 8})
	if got := s.shape(t, tab); got != zoomed {
		t.Errorf("a hidden list was resized, and the tab is\n%s\nand was\n%s", got, zoomed)
	}
}

// TestTheListIsItsStripWhileSomebodyIsOnTheStage: the focus moving either
// way wakes the list, which is how it hears of it; it is then one line in
// the corner, and after, the size it asks again (D-150).
func TestTheListIsItsStripWhileSomebodyIsOnTheStage(t *testing.T) {
	s := aScene(t)
	place := func() string {
		t.Helper()
		return must(t, s.tmux, "display-message", "-p", "-t", s.tab.List,
			"#{pane_floating_flag} #{pane_left},#{pane_top} #{pane_width}x#{pane_height}")
	}
	// with its history: in a strip of one line, what was typed scrolls out
	typed := func() int {
		t.Helper()
		return strings.Count(must(t, s.tmux, "capture-pane", "-p", "-J", "-S", "-", "-t", s.tab.List), "^[[24~")
	}
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 8})
	before := typed()

	must(t, s.tmux, "select-pane", "-t", s.a)
	if got := typed(); got != before+1 {
		t.Errorf("the focus went to the stage and the list was woken %d times", got-before)
	}
	s.show(t, Desire{Staged: s.a, Width: 17, Height: 1})
	if got := place(); got != "1 142,1 17x1" {
		t.Errorf("the list asked to be its strip, 17 by 1, and is %s", got)
	}

	// counted afresh: the strip rewrapped what was typed before
	before = typed()
	must(t, s.tmux, "select-pane", "-t", s.tab.List)
	if got := typed(); got != before+1 {
		t.Errorf("the focus came back to the list and the list was woken %d times", got-before)
	}
	s.show(t, Desire{Staged: s.a, Width: 24, Height: 8})
	if got := place(); got != "1 135,1 24x8" {
		t.Errorf("back from its strip, the list asked for 24 by 8 and is %s", got)
	}
}

func TestMovingTheSelectionSendsOneHomeAndBringsTheNext(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{Staged: s.a})
	server := s.show(t, Desire{Staged: s.b})
	tab := s.tabWindow(t)
	if server.Panes[s.a].Window == tab || server.Panes[s.b].Window != tab || len(server.Borrowed()) != 1 {
		t.Errorf("a is in %s and b in %s, with the tab %s", server.Panes[s.a].Window, server.Panes[s.b].Window, tab)
	}
}

// TestNobodyLookingSendsEverythingHome: the tab is left for another window,
// and the next look gives the agent back without being asked to.
func TestNobodyLookingSendsEverythingHome(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{Staged: s.b})
	must(t, s.tmux, "select-window", "-t", "home:0")
	if server := s.show(t, Desire{Staged: s.b}); len(server.Borrowed()) != 0 {
		t.Errorf("nobody is looking at the tab and %v is still away", server.Borrowed())
	}
}

// TestAnAgentWhoseWindowWasKilledIsNotLost: its window goes while it is on the
// stage, and the stand-in with it. The agent stays, and when it leaves the
// stage it has a window to go to.
func TestAnAgentWhoseWindowWasKilledIsNotLost(t *testing.T) {
	s := aScene(t)
	server := s.show(t, Desire{Staged: s.b})
	must(t, s.tmux, "kill-pane", "-t", server.Panes[s.b].StandIn)

	server = s.show(t, Desire{Staged: s.b})
	if pane, alive := server.Panes[s.b]; !alive || pane.Window != s.tabWindow(t) || !server.holding(pane.StandIn) {
		t.Fatalf("the agent is not back on the stage with a place to return to: %+v (alive = %v)", pane, alive)
	}
	server = s.show(t, Desire{})
	if pane, alive := server.Panes[s.b]; !alive || pane.Window == s.tabWindow(t) || pane.StandIn != "" {
		t.Errorf("the agent did not get a window of its own: %+v (alive = %v)", pane, alive)
	}
	if got := server.Where(s.b); !strings.HasPrefix(got, "home:") {
		t.Errorf("it went to %q, and came from session home", got)
	}
}

// TestAnAgentThatClosesOnTheStageLeavesTheTabWhole: the stage's cell goes with
// it, leaving the tab its floating list alone, and the stand-in comes back
// from the place it was holding, under the list floating as it asks.
func TestAnAgentThatClosesOnTheStageLeavesTheTabWhole(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{Staged: s.b, Width: 24, Height: 8})
	must(t, s.tmux, "kill-pane", "-t", s.b)

	server := s.show(t, Desire{Staged: s.b, Width: 24, Height: 8})
	stage, found := server.Stage(s.tab.List)
	if !found || server.Panes[stage].Role != roleStandIn {
		t.Fatalf("the stage holds %q (found = %v), and should hold the stand-in", stage, found)
	}
	if place := must(t, s.tmux, "display-message", "-p", "-t", s.tab.List,
		"#{pane_floating_flag} #{pane_left},#{pane_top} #{pane_width}x#{pane_height}"); place != "1 135,1 24x8" {
		t.Errorf("the list is %s, and asks to float at 24 by 8", place)
	}
	if got := must(t, s.tmux, "display-message", "-p", "-t", stage, "#{pane_floating_flag} #{pane_width}"); got != "0 160" {
		t.Errorf("the stand-in is %s, and is to be the whole tab", got)
	}
}

// TestAWindowWhoseAgentClosedOnTheStageGetsItsNameBack: the hold on the
// window's naming was written on the agent's pane, which is gone, and on the
// stand-in, which comes back from the window and gives the name back as it
// leaves.
func TestAWindowWhoseAgentClosedOnTheStageGetsItsNameBack(t *testing.T) {
	s := aScene(t)
	home := must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{window_id}")
	s.show(t, Desire{Staged: s.a})
	if got := must(t, s.tmux, "show-options", "-w", "-t", home, "automatic-rename"); got != "automatic-rename off" {
		t.Fatalf("while its agent is away the window has %q", got)
	}
	must(t, s.tmux, "kill-pane", "-t", s.a)

	server := s.show(t, Desire{Staged: s.a})
	if stage, found := server.Stage(s.tab.List); !found || server.Panes[stage].Role != roleStandIn ||
		server.Panes[stage].Renamed != "" {
		t.Fatalf("the stage holds %+v", server.Panes[stage])
	}
	if got := must(t, s.tmux, "show-options", "-w", "-t", home, "automatic-rename"); got != "" {
		t.Errorf("the window its agent closed in was left with %q", got)
	}
}

// TestGivingBackTwiceIsGivingBackOnce: the list, a stand-in left alone and
// `restore` may all send one pane home, and a swap done twice is a swap
// undone.
func TestGivingBackTwiceIsGivingBackOnce(t *testing.T) {
	s := aScene(t)
	server := s.show(t, Desire{Staged: s.a})
	home := server.Panes[server.Panes[s.a].StandIn].Window
	step := giveBack(server.Panes[s.a])
	for range 2 {
		if _, err := s.tmux.run(step...); err != nil {
			t.Fatalf("giving back: %v", err)
		}
	}
	if got := s.see(t).Panes[s.a].Window; got != home {
		t.Errorf("%s is in %s after being given back twice, and lives in %s", s.a, got, home)
	}
}

// TestTheStandInIsAnEmptyPane: no program runs in it, and what the list has
// it say is written into it.
func TestTheStandInIsAnEmptyPane(t *testing.T) {
	s := aScene(t)
	stage, found := s.show(t, Desire{}).Stage(s.tab.List)
	if !found {
		t.Fatal("the tab has no stage")
	}
	if pid := must(t, s.tmux, "display-message", "-p", "-t", stage, "#{pane_pid}"); pid != "" {
		t.Errorf("the stand-in runs a program, pid %s", pid)
	}
	if err := s.tmux.paint(stage, Frame(Showing{Title: "alpha", Lines: []string{"alpha is on screen in home:0"}}, 80, 10)); err != nil {
		t.Fatalf("paint: %v", err)
	}
	if got := must(t, s.tmux, "capture-pane", "-p", "-t", stage); !strings.Contains(got, "alpha is on screen in home:0") {
		t.Errorf("the stand-in shows %q", got)
	}
	if got := must(t, s.tmux, "display-message", "-p", "-t", stage, "#{pane_title} #{cursor_flag}"); got != "alpha 0" {
		t.Errorf("its title and cursor are %q", got)
	}
}

// TestLeavingTheTabSendsTheAgentHomeWithNobodyAsked is the rule everything
// leans on, kept by the server: the hooks the borrow left behind give the
// pane back the moment the tab is left, by whatever way, and nothing of this
// program runs in between.
func TestLeavingTheTabSendsTheAgentHomeWithNobodyAsked(t *testing.T) {
	for way, leave := range map[string]func(s scene){
		"another window":  func(s scene) { must(t, s.tmux, "select-window", "-t", "home:0") },
		"another session": func(s scene) { must(t, s.tmux, "switch-client", "-c", s.client, "-t", "=work") },
		"detaching":       func(s scene) { must(t, s.tmux, "detach-client", "-t", s.client) },
		// two windows trade places and the terminal stays where it was,
		// which is now the other one
		"the tab moved from under the terminal": func(s scene) {
			must(t, s.tmux, "swap-window", "-s", "home:"+s.tabWindow(t), "-t", "home:0")
		},
	} {
		t.Run(way, func(t *testing.T) {
			s := aScene(t)
			must(t, s.tmux, "new-session", "-d", "-s", "work", "sleep", "600")
			home := must(t, s.tmux, "display-message", "-p", "-t", s.b, "#{window_id}")
			if server := s.show(t, Desire{Staged: s.b}); server.Panes[s.b].Window != s.tabWindow(t) {
				t.Fatalf("%s did not reach the stage", s.b)
			}
			leave(s)
			server := s.see(t)
			if server.Visible(s.tab.List) {
				t.Fatal("the tab is still on screen")
			}
			if got := server.Panes[s.b]; got.Window != home || got.StandIn != "" || got.HomeSession != "" {
				t.Errorf("the tab was left and the agent is not home: %+v", got)
			}
			if stage, found := server.Stage(s.tab.List); !found || server.Panes[stage].Role != roleStandIn {
				t.Errorf("the stage holds %q", stage)
			}
		})
	}
}

// TestATerminalComingToItsWindowFindsTheAgentThere: with the tab on screen
// in one terminal, a second one goes to the window a borrowed agent lives in.
// The agent is back before that window is drawn, and is not taken again while
// the terminal stays.
func TestATerminalComingToItsWindowFindsTheAgentThere(t *testing.T) {
	s := aScene(t)
	agent := must(t, s.tmux, "new-session", "-d", "-s", "work", "-P", "-F", "#{pane_id}", "sleep", "600")
	home := must(t, s.tmux, "display-message", "-p", "-t", agent, "#{window_id}")
	must(t, s.tmux, "new-window", "-t", "work:", "sleep", "600")
	viewer(t, s.tmux, "work")
	if server := s.show(t, Desire{Staged: agent}); server.Panes[agent].Window != s.tabWindow(t) {
		t.Fatalf("%s did not reach the stage", agent)
	}

	must(t, s.tmux, "select-window", "-t", "work:"+home)
	server := s.see(t)
	if !server.Visible(s.tab.List) {
		t.Fatal("the tab is no longer on screen in the first terminal")
	}
	if got := server.Panes[agent]; got.Window != home || got.StandIn != "" {
		t.Fatalf("a terminal came to its window and the agent is not there: %+v", got)
	}
	if server := s.show(t, Desire{Staged: agent}); len(server.Borrowed()) != 0 {
		t.Errorf("the agent was taken from under the terminal looking at it: %v", server.Borrowed())
	}
	// and with a server read before the terminal came, tmux refuses the swap
	// as it runs it
	stale := s.see(t)
	stale.Panes[agent] = unseen(stale.Panes[agent])
	if step, more := Next(stale, s.tab.List, agent, 0, 0); !more {
		t.Fatal("nothing was planned on the old read")
	} else {
		s.tab.do(step)
	}
	if got := s.see(t).Panes[agent]; got.Window != home {
		t.Errorf("a swap planned on an old read went through: %+v", got)
	}

	must(t, s.tmux, "select-window", "-t", "work:1")
	if server := s.show(t, Desire{Staged: agent}); server.Panes[agent].Window != s.tabWindow(t) {
		t.Errorf("the terminal left and the agent did not come back to the stage: %+v", server.Panes[agent])
	}
}

// unseen is a pane as it was read before anybody came to its window.
func unseen(pane Pane) Pane {
	pane.Views = slices.Clone(pane.Views)
	for i := range pane.Views {
		pane.Views[i].WindowActive = false
	}
	return pane
}

// TestTheListIsWokenWhenATerminalComesToTheTab, by the hooks, which type its
// key into its pane; and every key is kept until it is read, however many
// there are. The list here is a `sleep`, so its terminal shows what was typed.
func TestTheListIsWokenWhenATerminalComesToTheTab(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{})
	typed := func() int {
		t.Helper()
		return strings.Count(must(t, s.tmux, "capture-pane", "-p", "-J", "-t", s.tab.List), "^[[24~")
	}
	before := typed()
	for range 3 {
		must(t, s.tmux, "select-window", "-t", "home:0")
		if got := typed(); got != before {
			t.Fatalf("the tab was left and the list was woken %d times", got-before)
		}
		must(t, s.tmux, "select-window", "-t", "home:"+s.tabWindow(t))
		if got := typed(); got != before+1 {
			t.Fatalf("a terminal came to the tab and the list was woken %d times", got-before)
		}
		before++
	}
}

// TestHooksLeftBehindDoNothing: the tab is killed with its hooks still on the
// server, naming a window and a stand-in that are gone. An `if-shell` aimed
// at something that is gone tests the pane in front instead, so each test in
// them has to be false of every other pane: nothing moves, and nothing is
// typed into whatever pane is in front.
func TestHooksLeftBehindDoNothing(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{Staged: s.b})
	must(t, s.tmux, "select-window", "-t", "home:0")
	if server := s.see(t); len(server.Borrowed()) != 0 {
		t.Fatalf("the agent is not home: %v", server.Borrowed())
	}
	must(t, s.tmux, "set-hook", "-w", "-u", "-t", s.tabWindow(t), hookOf("window-layout-changed"))
	must(t, s.tmux, "kill-window", "-t", s.tabWindow(t))
	if hooks := must(t, s.tmux, "show-hooks", "-g"); !strings.Contains(hooks, hookName) {
		t.Fatal("the hooks went with the tab, and this is about the ones that stay")
	}

	before := must(t, s.tmux, "list-panes", "-a", "-F", "#{pane_id} #{window_id} #{pane_index}")
	for _, window := range []string{"home:1", "home:0", "home:1"} {
		must(t, s.tmux, "select-window", "-t", window)
	}
	if after := must(t, s.tmux, "list-panes", "-a", "-F", "#{pane_id} #{window_id} #{pane_index}"); after != before {
		t.Errorf("something moved:\n%s\nwas\n%s", after, before)
	}
	// every pane is a `sleep`, whose terminal shows what is typed into it
	for pane := range s.see(t).Panes {
		if got := must(t, s.tmux, "capture-pane", "-p", "-t", pane); strings.Contains(got, "^[") {
			t.Errorf("a key was typed into %s: %q", pane, got)
		}
	}
}

// TestAWindowKeepsItsNameWhileItsAgentIsOnTheStage: a window tmux names after
// its active pane would be named after the stand-in, so its naming is held
// off for as long as the agent is away, and given back by whatever sends the
// agent home: here, the hooks.
func TestAWindowKeepsItsNameWhileItsAgentIsOnTheStage(t *testing.T) {
	s := aScene(t)
	home := must(t, s.tmux, "display-message", "-p", "-t", s.b, "#{window_id}")
	naming := func() string {
		t.Helper()
		return must(t, s.tmux, "show-options", "-w", "-t", home, "automatic-rename")
	}
	if got := naming(); got != "" {
		t.Fatalf("the window starts with %q", got)
	}
	if server := s.show(t, Desire{Staged: s.b}); server.Panes[s.b].Renamed != home {
		t.Fatalf("the borrowed pane does not say its window's name is held: %+v", server.Panes[s.b])
	}
	if got := naming(); got != "automatic-rename off" {
		t.Errorf("while its agent is away the window has %q", got)
	}
	must(t, s.tmux, "select-window", "-t", "home:0")
	server := s.see(t)
	if got := naming(); got != "" || server.Panes[s.b].Renamed != "" || !server.Panes[s.b].AutoRename {
		t.Errorf("once its agent was home the window was left with %q: %+v", got, server.Panes[s.b])
	}

	// and a window somebody named is not touched at all
	must(t, s.tmux, "rename-window", "-t", home, "mine")
	must(t, s.tmux, "select-window", "-t", "home:"+s.tabWindow(t))
	server = s.show(t, Desire{Staged: s.b})
	if got := server.Panes[s.b]; got.Window != s.tabWindow(t) || got.Renamed != "" || naming() != "automatic-rename off" {
		t.Errorf("a window that was given its name: %+v, with %q", got, naming())
	}
	must(t, s.tmux, "select-window", "-t", "home:0")
	if got := naming(); got != "automatic-rename off" {
		t.Errorf("the window somebody named was left with %q", got)
	}
}

// TestATabWhoseListIsKilledClosesItself: the list is the tab's only program,
// and however it goes the server sends the agent home and closes what is
// left, with nothing of this program running.
func TestATabWhoseListIsKilledClosesItself(t *testing.T) {
	s := aScene(t)
	server := s.show(t, Desire{Staged: s.a})
	standIn := server.Panes[s.a].StandIn
	home := server.Panes[standIn].Window
	must(t, s.tmux, "kill-pane", "-t", s.tab.List)

	server = s.see(t)
	if got := server.Panes[s.a]; got.Window != home || got.StandIn != "" {
		t.Errorf("the agent was not given back: %+v", got)
	}
	if _, there := server.Panes[standIn]; there {
		t.Error("the stand-in is still there")
	}
	if out, err := bare(s.tmux, "has-session", "-t", "="+tabSession); err == nil {
		t.Errorf("the tab's session outlived the tab: %s", out)
	}
	if hooks := must(t, s.tmux, "show-hooks", "-g"); strings.Contains(hooks, hookName) {
		t.Errorf("the tab's hooks outlived the tab:\n%s", hooks)
	}
}

func TestClosingSendsEverythingHomeAndLeavesNothing(t *testing.T) {
	s := aScene(t)
	server := s.show(t, Desire{Staged: s.a})
	home := server.Panes[server.Panes[s.a].StandIn].Window
	if err := Close(s.tmux, quiet); err != nil {
		t.Fatalf("Close: %v", err)
	}
	server = s.see(t)
	for _, pane := range server.Panes {
		if pane.Role != "" || pane.StandIn != "" {
			t.Errorf("%s is left over: %+v", pane.ID, pane)
		}
	}
	if server.Panes[s.a].Window != home || server.Panes[s.b].ID == "" {
		t.Errorf("the agents are not both at home: %+v", server.Panes)
	}
	if out, err := bare(s.tmux, "has-session", "-t", "="+tabSession); err == nil {
		t.Errorf("the tab's session outlived the tab: %s", out)
	}
	if hooks := must(t, s.tmux, "show-hooks", "-g"); strings.Contains(hooks, hookName) {
		t.Errorf("the tab's hooks outlived the tab:\n%s", hooks)
	}
}

func TestEnterPutsTheFocusOnTheStage(t *testing.T) {
	s := aScene(t)
	server, err := s.tab.Enter(Desire{Staged: s.a})
	if err != nil {
		t.Fatalf("Enter: %v", err)
	}
	if !server.Panes[s.a].Active || !server.StageFocused(s.tab.List) {
		t.Errorf("the agent on the stage is not the tab's active pane: %+v", server.Panes[s.a])
	}
}

// TestEnterStaysOnTheListWhenTheStageIsEmpty: the stand-in takes no keys.
func TestEnterStaysOnTheListWhenTheStageIsEmpty(t *testing.T) {
	s := aScene(t)
	server, err := s.tab.Enter(Desire{})
	if err != nil {
		t.Fatalf("Enter: %v", err)
	}
	if !server.Panes[s.tab.List].Active {
		t.Error("the focus went to a stand-in")
	}
}

// TestTheREADMEsKeys sources the tmux side the README gives and types its keys
// in the terminal looking at the tab: Alt Tab moves the focus from the list to
// the stage and back, and from a zoomed stage to the list, which unzooms it;
// and Alt Shift o on the stage is o typed into the list. The list here is a
// `sleep`, so its terminal shows what was typed.
//
// A key is typed as the bytes a terminal sends for it, not given to tmux by
// name, because the name is what a binding gets wrong: tmux asks a terminal
// with extended keys for modifyOtherKeys, Ghostty then sends Alt Shift o as
// `CSI 27;4;79~`, and tmux calls that M-S-O, which a binding of M-O never
// sees [measured on 3.8].
func TestTheREADMEsKeys(t *testing.T) {
	s := aScene(t)
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var bindings strings.Builder
	for _, block := range strings.Split(string(readme), "```tmux\n")[1:] {
		text, _, _ := strings.Cut(block, "```")
		bindings.WriteString(text)
	}
	conf := filepath.Join(t.TempDir(), "tmux.conf")
	if err := os.WriteFile(conf, []byte(bindings.String()), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	must(t, s.tmux, "source-file", conf)

	tab := s.tabWindow(t)
	s.show(t, Desire{Staged: s.a})
	// A key typed in a terminal is handled by the server after `send-keys`
	// returns, and what a pane echoes arrives after that.
	press := func(key string, done func() bool) {
		t.Helper()
		must(t, s.terminal, append([]string{"send-keys", "-H"}, strings.Fields(fmt.Sprintf("% x", key))...)...)
		for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%q was typed, and the tab is\n%s", key, s.shape(t, tab))
			}
		}
	}
	const altTab, altShiftTab, altShiftO = "\x1b[27;3;9~", "\x1b[27;4;9~", "\x1b[27;4;79~"
	focusOn := func(pane string) func() bool {
		return func() bool {
			return must(t, s.tmux, "display-message", "-p", "-t", pane, "#{window_zoomed_flag}#{pane_active}") == "01"
		}
	}
	typed := func(pane, keys string) func() bool {
		return func() bool { return strings.Contains(must(t, s.tmux, "capture-pane", "-p", "-t", pane), keys) }
	}

	press(altTab, focusOn(s.a))
	press(altShiftO, typed(s.tab.List, "o"))
	if typed(s.tab.List, "^[O")() {
		t.Error("Alt Shift o on the stage reached the list as itself, and was to be o")
	}
	press(altTab, focusOn(s.tab.List))
	press(altShiftO, typed(s.tab.List, "^[O"))
	press(altTab, focusOn(s.a))
	must(t, s.tmux, "resize-pane", "-Z", "-t", s.a)
	press(altTab, focusOn(s.tab.List))

	// Alt Shift Tab hides the list, from the list or from the stage, and
	// shows it again, the focus staying on the stage
	hidden := func(want string) func() bool {
		return func() bool {
			return must(t, s.tmux, "display-message", "-p", "-t", s.a, "#{window_zoomed_flag}#{pane_active}") == want
		}
	}
	press(altShiftTab, hidden("11"))
	press(altShiftTab, hidden("01"))
	press(altShiftTab, hidden("11"))
	press(altTab, focusOn(s.tab.List))
	if got := must(t, s.tmux, "capture-pane", "-p", "-t", s.a); strings.TrimSpace(got) != "" {
		t.Errorf("the agent on the stage was typed into: %q", got)
	}
}

// TestGoingToAnAgentLeavesTheTabAndLandsOnIt: the agent is given back first,
// so the terminal lands in the window it lives in and not on the tab.
// Where the terminal lands is core's jump and agent-notify-tmux's, tested
// there; what is the tab's is that the jump finds everything home.
func TestGoingToAnAgentSendsEverythingHomeBeforeTheJump(t *testing.T) {
	s := aScene(t)
	s.show(t, Desire{Staged: s.b})
	var jumps []string
	s.tab.Focus = func(key string) error {
		jumps = append(jumps, key)
		if away := s.see(t).Borrowed(); len(away) != 0 {
			t.Errorf("the jump was asked with something still away: %v", away)
		}
		return nil
	}
	if _, err := s.tab.GoTo("claude:b"); err != nil {
		t.Fatalf("GoTo: %v", err)
	}
	if len(jumps) != 1 || jumps[0] != "claude:b" {
		t.Errorf("the jumps asked were %q, and one to claude:b was wanted", jumps)
	}
}

// TestASessionThatClosesTakesNoAgentFromAnother: the tab was opened from a
// session that is then killed, with another session's agent on the stage. The
// tab lives in its own session, so the kill only unlinks it.
func TestASessionThatClosesTakesNoAgentFromAnother(t *testing.T) {
	s := aScene(t)
	other := must(t, s.tmux, "new-session", "-d", "-s", "work", "-P", "-F", "#{pane_id}", "sleep", "600")
	s.show(t, Desire{Staged: other})
	if s.see(t).Panes[other].Window != s.tabWindow(t) {
		t.Fatal("the other session's agent did not reach the stage")
	}
	must(t, s.tmux, "kill-session", "-t", "=home")
	server := s.see(t)
	if _, alive := server.Panes[other]; !alive {
		t.Fatal("killing the session the tab was shown in killed another session's agent")
	}
	if server = s.show(t, Desire{Staged: other}); server.Panes[other].StandIn != "" {
		t.Errorf("nobody is looking any more and the agent is still away: %+v", server.Panes[other])
	}
	if got := server.Where(other); got != "work:0" {
		t.Errorf("the agent went back to %q, and lives in work:0", got)
	}
}

// TestTheTabTakesItsName from `tab_name`, which the status line shows (D-149).
func TestTheTabTakesItsName(t *testing.T) {
	tmux := aServer(t)
	client, _ := viewer(t, tmux, "home")
	if err := Open(tmux, client, "cockpit", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := must(t, tmux, "display-message", "-p", "-t", "="+tabSession+":", "#{window_name}"); got != "cockpit" {
		t.Errorf("the tab's window is called %q", got)
	}
}

// TestATabNameEndingInASemicolonIsTheName: tmux reads an argument that ends
// in `;` as the end of a command [measured on 3.8], and the name is the
// user's, who may end it in anything. The window beside what is left of an
// old tab is named the same way.
func TestATabNameEndingInASemicolonIsTheName(t *testing.T) {
	tmux := aServer(t)
	client, _ := viewer(t, tmux, "home")
	if err := Open(tmux, client, "agents;", idle); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := must(t, tmux, "display-message", "-p", "-t", "="+tabSession+":", "#{window_name}"); got != "agents;" {
		t.Errorf("the tab's window is called %q", got)
	}

	// What is left of an old tab: its session, and no list in it.
	old := must(t, tmux, "new-window", "-d", "-t", "="+tabSession+":", "-P", "-F", "#{pane_id}", "sleep", "600")
	server, err := tmux.Observe()
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	list, _ := server.List()
	must(t, tmux, "kill-pane", "-t", list.ID)
	if _, err := create(tmux, "agents;", idle, 160, 40); err != nil {
		t.Fatalf("a tab beside what is left of an old one: %v", err)
	}
	server, _ = tmux.Observe()
	list, found := server.List()
	if !found || list.ID == old {
		t.Fatalf("no new tab was made: %+v", list)
	}
	if got := must(t, tmux, "display-message", "-p", "-t", list.ID, "#{window_name}"); got != "agents;" {
		t.Errorf("the new tab's window is called %q", got)
	}
}
