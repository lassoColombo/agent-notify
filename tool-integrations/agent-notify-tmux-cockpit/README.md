# agent-notify-tmux-cockpit

A tab of tmux given over to your agents. It has two panes:

- **The list, floating in the top right corner:** every agent running in a
  pane of this tmux server, grouped by what it wants from you (needs you,
  broke, finished, working, idle), one line each: the key that puts it on
  the stage, its name, and how long it has been in that state. A group
  starts with its state's glyph, in the state's colour, and runs down a
  thread of that colour, dimmed, to its last row.
  The wait is bold for an agent waiting on you, and turns gold for one that
  has been working for more than fifteen minutes, which is more often stuck
  than busy. Under them, under a rule that says **in background**: the
  sessions running outside every tmux server, each with its state's glyph,
  no key, its name dimmed, and its wait. These are shown, not
  selected, because there is no pane to borrow (see below).
- **The stage, the whole tab under it:** the selected agent's own pane. Not a
  copy of it: the pane itself, borrowed from the window it lives in for as
  long as the tab is on screen.

```
 Do you want to proceed?                    ┌──────────────────────┐
 ❯ 1. Yes                                   │ ▲ 1 alpha         2s │
   2. No                                    │ ↻ 2 beta         31s │
                                            │ ╰ 3 gamma        24m │
                                            │ ? keys               │
                                            └──────────────────────┘
```

While you are on the stage, typing into the agent, the list is one line: a
glyph per agent, a cell apart, and the selected agent's name. The selected
agent's glyph is in its state's colour, and so is any that needs you; the
others are their colour dimmed.

```
 Do you want to proceed?                              ┌──────────────────┐
 ❯ 1. Yes                                             │ ▲  ↻  ↻  alpha   │
   2. No                                              └──────────────────┘
```

That is all the list says, on purpose (D-132). Where an agent lives is what
`o` is for, what it said is on the stage, and its model, spend and history
are in the picker.

The list is a panel of its own (D-143), floating over the stage (D-146), in
the ground and the border every pane of yours has (D-152): your
`window-active-style` while the focus is on it, your `window-style` while it
is on the stage, and your pane borders. A cell of margin keeps its lines off
the border. The selected row is the one thing on overlay; the key for the
rest sits at its foot, on the list's ground. Every colour it paints is yours
to change (see Configuration). It is as big as what it
shows, so that it covers no more of the agent than it has to: as wide as its
widest line, up to `list_width` and half the tab, and as tall as its lines,
up to the tab. It grows when an agent or a longer name comes and shrinks when
it goes. No line is left between two groups: a group ends where its thread
does (D-150, D-152).

Its place is the corner. Move it by hand and it is put back at its next
look, and so it is when the terminal grows, which leaves a floating pane
where it was. Its border is the one every pane of yours has, from your
`pane-border-style` and `pane-active-border-style`. `Alt Shift Tab` hides it and shows it again (D-148).

Its size is yours once you resize it, with the mouse or with a key (D-147):
from then on it keeps the size you left it, in the corner, whatever it
shows, up to the whole tab. Close the tab with `q` and open it again for a
list that fits itself.

It is one line whenever the focus is on the stage (D-150), whatever size you
gave it, and takes its size back once the focus is on it again: it hears of
the focus moving from a hook on the tab's window (see below), by a key or by
the mouse. Resizing it resizes nothing under it, so the agent is not
redrawn for it.

Because the stage holds the real pane, everything in it is tmux's own: what
you type reaches the agent as it would anywhere, Shift+Enter included; copy
mode, the wheel and the mouse work; and the agent draws itself for the size
it is given rather than being re-wrapped. `agent-notify focused` is right
about it too, since the pane in front of you is the agent's.

## In background: provisional

Claude Code runs some sessions in a background daemon: the one a `/compact`
hands its conversation to, and the one `/resume` opens when the session it
picked is already running there. Such a session has no `$TMUX`, and a window
can show it from any pane, but Claude writes nowhere which window shows it. So
it cannot be placed on a pane, and the list shows it apart instead. A session
belongs in this group when tmux's capture found no server and no other
integration placed it. That rule is a stand-in, and a session in a plain
terminal would fall under it too. It should be revisited once the window
showing a session can be known (plan.md D-128).

## Keys

| Where | Key | Does |
| --- | --- | --- |
| list | `j` `k`, arrows, `Ctrl j/k/n/p`, `Alt j/k` | move the cursor; the stage follows once it rests |
| list | `g` `G` | first, last |
| list | `{` `}` | the first agent of the group before, or of the next; `{` goes to the first of its own group first |
| list | `1` … `9` | the agent with that key onto the stage now, the focus left on the list to jump again |
| list | `Enter` | onto the stage now, rested or not, and the focus with it |
| list | `o` | go to where the agent lives, leaving the tab: `agent-notify focus-session`, as a banner's tap does |
| list | `q` | close the tab |
| list | `?` | the keys, in place of the agents, until the next key |
| list | `F12` | look at the server now; the tab's hooks type it (see below) |
| stage | `Alt Shift o` | the list's `o` |
| stage | anything else | it is the agent's pane |
| either | `Alt Tab` | the focus from the list to the stage and back; from a hidden list, to the list, which shows it |
| either | `Alt Shift Tab` | hide the list, the focus on the stage; show it again, the focus left there |
| anywhere | `Alt i` | show the tab; on the tab, go back to the window before |

`Alt i`, `Alt Tab`, `Alt Shift o` and `Alt j/k` come from your tmux
configuration, not from this program (see below). The list's own keys are
yours to change under `keys` (see Configuration), and `?` shows the ones in
force.

## Borrowing a pane

Selecting an agent swaps its pane with the **stand-in** (`swap-pane -d -Z`),
an empty pane: one tmux made with no program in it. The stand-in takes the
agent's cell in the window it lives in, so that window keeps its layout, its
zoom, its active pane and its name; the agent takes the stand-in's cell on the
stage. Giving it back is the same swap again. Moving the cursor to another
agent sends the first one home and brings the next in a single tmux
invocation.

Four rules hold it together:

- **An agent is away from home only while the tab is on screen and the window
  it lives in is not.** Leave the tab, by any key, and the agent is home
  before the window you arrive at is drawn. tmux does that by itself, from
  hooks the borrow wrote as it swapped (see below), so it holds whether or
  not this program is running. The window an agent lives in looks untouched
  whenever you are in it.
- **Nothing is taken from under a terminal.** An agent whose window some
  terminal is showing stays there; the stage says where it is, and takes it
  once that terminal has left. A second terminal that goes to the window of
  the agent on your stage finds the agent, not a stand-in.
- **The cursor has to rest, and so do you.** A pane is swapped in about a
  tenth of a second after the cursor stops on it (`settle`), so going down a list of six
  does not resize six agents; and as long after you arrive at the tab, so
  passing through it on the way to another window resizes none.
- **Nothing arrives under your hands.** While the focus is on the stage the
  cursor does not move by itself. If the agent you are typing into ends, its
  pane stays on the stage until you go back to the list.

### What it costs

An agent is resized when it comes onto the stage and again when it goes home,
so it redraws twice per visit. The list resizes nothing under it, so it
changes size whenever what it shows does, with you on the stage too. What it
covers, the top right corner of the agent's screen, is out of sight while it
is there.

And the stage is a pane of the tab's window: `kill-window` on the tab kills
the agent it is showing, and tmux runs nothing before a window dies that could
save it. Close the tab with `q`, or with `agent-notify-tmux-cockpit close`,
which is what the bindings below do.

## When something goes wrong

What the tab knows is written in tmux and nowhere else: options on the panes,
and the hooks that send a borrowed pane home. The list never acts on a memory
of what it did: whenever something prompts it, and every five seconds
besides, it reads the server and does whatever is left to do. So a tab found
in any state comes right, and no failure takes an agent with it:

| What happens | What follows |
| --- | --- |
| The list dies, however it dies | The tab's window is left without its list, and a hook on it sends the agent home, takes the hooks away and closes the stand-in, which closes the tab. |
| The stand-in is closed | On the stage, the list makes another. Holding an agent's place, see the next line. |
| The window the agent lives in is killed | The agent, on the stage, survives it. It gets a window of its own in the session it came from. |
| The agent's pane closes on the stage | The stand-in comes back to the tab from the place it was holding, and the next agent takes the stage. |
| The session the tab was opened in is killed | The tab lives in a hidden session of its own, `_agents`, and is only linked into yours, so it is unlinked and nothing else. |
| The hooks are wiped | The list's own look sends home what should be home, within five seconds, and the next borrow writes them again. |
| Anything else | `agent-notify-tmux-cockpit restore` sends every borrowed pane home, with or without a tab. |

The options, if you want to look:

| Option | On | Holds |
| --- | --- | --- |
| `@agent-notify-tab` | the tab's window | `1` |
| `@agent-notify-tab-role` | the tab's two panes | `list` or `stand-in` |
| `@agent-notify-stand-in` | a borrowed pane | the pane holding its place |
| `@agent-notify-home-session` | a borrowed pane | the session it came from |
| `@agent-notify-renamed` | a borrowed pane | the window whose `automatic-rename` is off until it is back |
| `@agent-notify-list-width`, `@agent-notify-list-height` | the list | the size it was given, inside its border |
| `@agent-notify-list-resized` | the list | `1` once you resized it, and the size is yours |
| `@agent-notify-list-strip` | the list | `1` while it is one line, a size that is neither written down nor taken for yours |

And the hooks, each a member named `agent-notify-tab` of the hook it is on, so
that yours are left as they are (`tmux show-hooks -g | grep agent-notify-tab`):

| Hook | Runs |
| --- | --- |
| `session-window-changed`, `client-session-changed`, `client-attached`, `client-detached`, `after-swap-window`, on the server | With no terminal on the tab, the borrowed pane goes home. With one, the pane goes home all the same if a terminal has come to the window it lives in, and the list is woken: `F12` is typed into its pane (`send-keys`). |
| `window-layout-changed`, on the tab's window | The list is woken; or, if the list is what went, the tab closes itself. |
| `window-pane-changed`, on the tab's window | The list is woken, with a terminal on the tab: the focus moved between it and the stage. |

They are written whole by every borrow, with the ids of the pane and its
stand-in in them, and taken away when the tab closes. Ones left behind by a
tab that was killed do nothing and say nothing: every test in them names the
window or pane it is about, and is false of all the others.

`agent-notify-tmux`'s marks are options of the agent's pane, so they come onto
the stage with it: while an agent is borrowed, its glyph is on the tab's window
in the status line, and back on its own window once it goes home.

## Commands

```
agent-notify-tmux-cockpit open [client]   show the tab, making it if there is none; on the tab, go back
agent-notify-tmux-cockpit close           send every agent home and close the tab
agent-notify-tmux-cockpit restore         send every agent home
```

`list` is what the tab runs in its own pane, and its only program. There is
one tab per tmux server. It lists the agents of that server only, plus the
background group above: an agent in another server or in a plain
terminal has no pane to borrow, and the picker already lists everything.

## The tmux side

```tmux
bind -n M-i run-shell "agent-notify-tmux-cockpit open '#{client_name}'"
bind -n M-Tab if -F "#{@agent-notify-tab}" { select-pane -t :.+ } { send-keys M-Tab }
bind -n M-BTab if -F "#{@agent-notify-tab}" {
  if -F "#{||:#{window_zoomed_flag},#{!=:#{@agent-notify-tab-role},list}}" { resize-pane -Z } { resize-pane -Z -t :.+ }
} { send-keys M-BTab }
bind -n M-S-O if -F "#{&&:#{@agent-notify-tab},#{!=:#{@agent-notify-tab-role},list}}" { send-keys -t :.+ o } { send-keys M-S-O }
bind -n M-j if -F "#{==:#{@agent-notify-tab-role},list}" { send-keys M-j } { select-pane -D }
bind -n M-k if -F "#{==:#{@agent-notify-tab-role},list}" { send-keys M-k } { select-pane -U }
```

`Alt Tab` selects the tab's other pane, which is the stage from the list and
the list from the stage (D-146), and the list is one line or whole
accordingly (D-150). A hidden list is the stage zoomed, tmux's
own zoom, which hides floating panes: `Alt Shift Tab` zooms the stage, from
either pane, and on a zoomed tab unzooms it (D-148); `Alt Tab` on a zoomed
tab selects the list, which unzooms it too. `M-BTab` is the name tmux gives
Alt Shift Tab as Ghostty sends it with extended keys, `CSI 27;4;9~`. Every swap keeps a zoomed window zoomed, so
a hidden list stays hidden whoever comes onto the stage; it goes on running
unseen, and `Alt Shift o` types `o` into it, seen or not: the list is what
sends everything home and asks for the jump from its own pane, which is what
makes the terminal that moves the one showing the tab (plan.md D-140,
D-142).
`Alt Shift o` rather than `Alt o` keeps the tab's keys off the ones a
configuration is likely to use already. Its name is `M-S-O`, with the Shift
kept, not `M-O`: with `extended-keys` on, tmux asks the terminal to report
modified keys, and Ghostty, for one, then sends it as `CSI 27;4;79~`, which
tmux calls `M-S-O`. A terminal that reports no modified keys sends `ESC O`,
which tmux calls `M-O`.

`Alt Shift o` types `o` and `Alt j/k` type `M-j`/`M-k`, which are the
list's defaults for `go_to`, `down` and `up`: if you take those keys off
them under `keys`, type yours here instead.

Outside the tab, `Alt Tab` and `Alt Shift o` reach the program in the pane as
usual and `Alt j/k` move between panes. And wherever you bind `kill-window`,
tmux's own prefix `&` included, let the tab close itself instead:

```tmux
bind & if -F "#{@agent-notify-tab}" { run-shell "agent-notify-tmux-cockpit close" } { confirm-before kill-window }
```

Two things to keep out of your configuration. A line that sets one of the
hooks above without an index (`set-hook -g session-window-changed …`) replaces
the whole hook, this program's member with it, every time the file is loaded:
give yours an index or a name (`session-window-changed[mine]`). And nothing
here needs `focus-events`: the tab's `window-pane-changed` hook tells the
list when the focus moves between it and the stage.

## Configuration

Under `integrations.tmux-cockpit` in `~/.config/agent-notify/config.yaml`
(plan.md D-103).

| Key | Default | What it does |
| --- | --- | --- |
| `settings.tmux` | `tmux` on PATH | where tmux is, when this process's PATH does not say (D-101) |
| `settings.glyphs` | agent-notify-tmux's | what each state's group starts with, and its mark on one line, keyed on `kernel` |
| `settings.list_width` | `48` | the widest the list makes itself, in columns: it is as wide as its widest line, from 20 columns up to this, and never more than half the tab; a size you set by hand is yours, whatever this says |
| `settings.tab_name` | `agents` | the tab's window's name, which your status line shows; a tab already open keeps the old one until it is closed |
| `settings.settle` | `120ms` | how long the cursor rests on an agent before its pane comes onto the stage, and a terminal on the tab before anything does; 30ms at least, since a shorter rest swaps every agent a held key passes |
| `settings.colors` | Rosé Pine | the list's hues, by base24 slot, as `#rrggbb` (below) |
| `settings.keys` | below | the list's keys, by action (below) |

```yaml
integrations:
  tmux-cockpit:
    settings:
      tab_name: cockpit
      settle: 200ms
      colors:
        base08: "#ff6188"
      keys:
        go_to: [o, space]
        close: q
```

The colours have the picker's slot names, so a table written for one is
written for the other; a slot the list does not paint (`base0B`, say) is
refused by name, as the picker refuses one it does not.

| Slot | Default | Is |
| --- | --- | --- |
| `base01` | `#1f1d2e` | what a state's colour is dimmed toward, for a group's thread and the quieter marks on one line |
| `base02` | `#26233a` | the selected row |
| `base03` | `#6e6a86` | the background's rule |
| `base04` | `#8c88a6` | waits, idle, background names, what a key does, the stand-in's second line |
| `base05` | `#e0def4` | names, a wait on you, the stand-in's first line |
| `base08` | `#eb6f92` | needs you: its glyph and thread, its mark on one line |
| `base09` | `#f6c177` | broke, and a turn gone on too long |
| `base0A` | `#ebbcba` | the key at the foot |
| `base0C` | `#9ccfd8` | finished a turn |
| `base0D` | `#c4a7e7` | the jump keys, the keys on the keys' page |
| `base13` | `#fff0ee` | the selected row's key |
| `base14` | `#609fbb` | working |

The keys are by action, in bubbletea's names (`ctrl+j`, `alt+down`, `enter`,
`space`). A value is one key or a list of them, and replaces the default;
`[]` leaves an action with no key. A key given to two actions is refused, and
so is `f12`, which the tab's hooks type to wake the list.

| Action | Default | Does |
| --- | --- | --- |
| `down` | `j` `down` `ctrl+j` `ctrl+n` `alt+j` `alt+down` | the cursor down |
| `up` | `k` `up` `ctrl+k` `ctrl+p` `alt+k` `alt+up` | the cursor up |
| `first` | `g` `home` | the first agent |
| `last` | `G` `end` | the last agent |
| `choose` | `enter` | onto the stage now, and the focus with it |
| `jump` | `1` … `9` | the first key's agent onto the stage now, the second key's the second, and so on, the focus left on the list; each row shows its key |
| `next_group` | `}` | the first agent of the next group |
| `previous_group` | `{` | the first agent of the cursor's group, or of the one before |
| `go_to` | `o` | go to where the agent lives |
| `close` | `q` `ctrl+c` | close the tab |
| `help` | `?` | the keys in force, in place of the agents, until the next key; the foot says its key, or, with none, `choose`'s, `go_to`'s and `close`'s |

A configuration the list cannot use is refused, with the key it is under, by
every command, `close` and `restore` included: the tab does not open on it,
and one already open is closed with `q`.

No timeout is configurable: one tmux invocation is bounded at 2s, and one that
expires is left for the next look.

## Testing

`env -u GOROOT go test ./...`. The planning, the list and the cursor's rules
are tables. Everything about tmux itself — that a swap keeps both windows'
shapes, that the server sends an agent home with nothing of this program
running, that an agent outlives the window it was borrowed from — runs against
real tmux servers on private sockets with no configuration file, with a pane
of a second server as the attached terminal, and skips without tmux.

## Building

`make install` at the root, like every module. It is run from a key and never
by core: `agent-notify doctor` lists it as "yours to start".
