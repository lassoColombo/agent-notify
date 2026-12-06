package cockpit

import (
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/lassoColombo/agent-notify-tmux/tmuxserver"
)

// open is the `open` verb: Open, on the server the key was pressed in, with
// the tab's name out of the settings and this program as the list's command.
func open(binary string, given Settings, arguments []string) error {
	settings, err := Resolve(given)
	if err != nil {
		return err
	}
	tmux, err := serverAskedFrom(binary)
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	client := ""
	if len(arguments) > 0 {
		client = arguments[0]
	}
	return Open(tmux, client, settings.TabName, []string{executable, "cockpit", "list"})
}

// Open is the key that shows the tab: `client` is the terminal it was pressed
// in. The tab is made if there is none, linked into that terminal's session
// if it is not there yet, and selected; pressed on the tab itself, it goes
// back to the window before. A new tab's window is called `name`, and its
// list runs the command `list`.
func Open(tmux Tmux, client, name string, list []string) error {
	clients, err := tmux.Clients()
	if err != nil {
		return err
	}
	asker, found := tmuxserver.Latest(clients, func(one tmuxserver.Client) bool { return client == "" || one.Name == client })
	if !found {
		return fmt.Errorf("no terminal %q is attached to this tmux server", client)
	}
	session, window := asker.Session, asker.Window

	server, err := tmux.Observe()
	if err != nil {
		return err
	}
	tab, found := server.List()
	if !found {
		if tab, err = create(tmux, name, list, asker.WindowWidth, asker.WindowHeight); err != nil {
			return err
		}
	}

	if tab.Window == window {
		// No window before this one is nothing to go back to, not a failure.
		_, _ = tmux.run("last-window", "-t", session)
		return nil
	}
	var arguments []string
	if !slices.ContainsFunc(tab.Views, func(view View) bool { return view.SessionID == session }) {
		arguments = append(arguments, "link-window", "-d", "-s", tab.Window, "-t", session+":", ";")
	}
	_, err = tmux.run(append(arguments, "select-window", "-t", session+":"+tab.Window)...)
	return err
}

// create makes the tab in its hidden session, the size of the window it will
// first be shown over, and returns its list pane. The pane is marked in the
// invocation that makes it, so the tab exists from the first moment anybody
// can see the session. tmux refuses a second session of that name: if the key
// was pressed twice, the second finds the first one's tab; and if what is left
// of an old tab holds the name, the new one is a window beside it.
func create(tmux Tmux, name string, list []string, width, height int) (Pane, error) {
	target := "=" + tabSession + ":"
	// The name is the user's, and may end in anything.
	name = tmuxserver.Argument(name)
	session := append([]string{"new-session", "-d", "-s", tabSession, "-n", name,
		"-x", strconv.Itoa(width), "-y", strconv.Itoa(height)}, list...)
	// Nobody is attached to the hidden session, ever, so a server that
	// destroys unattached sessions would destroy it the moment this returns.
	_, refused := tmux.run(append(session, ";",
		"set-option", "-t", target, "destroy-unattached", "off", ";",
		"set-option", "-p", "-t", target, roleOption, roleList, ";",
		"set-option", "-w", "-t", target, tabOption, "1")...)
	if refused != nil {
		if server, err := tmux.Observe(); err == nil {
			if tab, found := server.List(); found {
				return tab, nil
			}
		}
		pane, err := tmux.run(append([]string{"new-window", "-d", "-t", target, "-n", name,
			"-P", "-F", "#{pane_id}"}, list...)...)
		if err != nil {
			return Pane{}, fmt.Errorf("cannot make the tab: %w (and before that: %v)", err, refused)
		}
		if _, err := tmux.run("set-option", "-p", "-t", pane, roleOption, roleList, ";",
			"set-option", "-w", "-t", pane, tabOption, "1"); err != nil {
			return Pane{}, err
		}
	}
	server, err := tmux.Observe()
	if err != nil {
		return Pane{}, err
	}
	tab, found := server.List()
	if !found {
		return Pane{}, fmt.Errorf("the tab was made and is not there")
	}
	return tab, nil
}
