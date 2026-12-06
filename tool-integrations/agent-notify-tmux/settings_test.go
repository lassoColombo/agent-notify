package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lassoColombo/agent-notify-tmux/cockpit"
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

// TestTheTabsTableIsTheIntegrations: the agents tab is configured under
// `integrations.tmux.settings.cockpit`, beside the marks' keys, and takes
// where tmux is and the glyphs from the integration (D-155).
func TestTheTabsTableIsTheIntegrations(t *testing.T) {
	got, err := readWith(t, `
integrations:
  tmux:
    settings:
      glyphs:
        working: W
      cockpit:
        tab_name: cockpit
        settle: 250ms
`)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	tab, err := cockpit.Resolve(got.Cockpit)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if tab.TabName != "cockpit" || tab.Settle != 250*time.Millisecond {
		t.Errorf("tab_name %q, settle %s", tab.TabName, tab.Settle)
	}
}

// TestAKeyTheTabDoesNotHaveIsRefusedByName, by core, as one of the marks'
// would be.
func TestAKeyTheTabDoesNotHaveIsRefusedByName(t *testing.T) {
	_, err := readWith(t, "integrations:\n  tmux:\n    settings:\n      cockpit:\n        stage: s\n")
	if err == nil || !strings.Contains(err.Error(), "stage") {
		t.Errorf("Read said %v, and was to name stage", err)
	}
}
