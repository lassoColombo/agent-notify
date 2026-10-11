package sessionwatcher

import (
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/lassoColombo/agent-notify/session"
	"github.com/lassoColombo/agent-notify/tool"
)

// Drawing, which is what core does with a display now.
//
// It used to keep one running and talk to it down a socket, and the socket is
// still there for anything that connects on its own — but a display core knows
// about is a program it RUNS: `render`, with the view on stdin, and it exits.
// That is the same shape as everything else here (D-38), and it is what lets
// one interface serve every integration.
//
// What it costs is a process per change, and the two things that keep that
// honest are here: a display is only woken for a change it asked about, and a
// render that would say nothing is not run at all.

// renderTimeout bounds one `render`. It is long for what a paint is, and
// deliberately: a display shells out to its own tool — zellij's rename can sit
// behind a wedged server — and the bound that matters is "this does not
// accumulate", not "this is quick".
const renderTimeout = 5 * time.Second

// A renderer is one display core runs, and the goroutine that runs it.
type renderer struct {
	name   string
	binary string
	logger *slog.Logger
	handingOver
}

// paint is a renderer's last step: a fork, with the view on its stdin, and it
// exits.
//
// It always asks to keep going. A display that failed is not a session that
// failed (R13): nothing is retried and nothing is remembered, and the next
// change hands over the whole world again, which repairs whatever this one did
// not draw.
func (r *renderer) paint(view session.View) bool {
	handed, err := json.Marshal(view)
	if err != nil {
		r.logger.Warn("a view could not be encoded", "display", r.name, "problem", err.Error())
		return true
	}
	if _, err := tool.RunWithInput(r.binary, renderTimeout, handed, session.MethodRender); err != nil {
		r.logger.Warn("render", "display", r.name, "problem", err.Error())
	}
	return true
}

// theRenderers is one per display core can run, rebuilt whenever what they
// answer is asked again.
//
// A display that is already running keeps its goroutine and its picture of what
// it was last shown across a rebuild, because neither the program on disk nor
// the world changed just because the configuration was re-read.
func (w *Watcher) startRenderers() {
	if w.renderers == nil {
		w.renderers = map[string]*renderer{}
	}
	settings := w.opened.Settings
	methods := w.methodsByIntegration()

	wanted := map[string]string{}
	for _, name := range everyIntegrationCoreCanRun(settings) {
		if slices.Contains(methods[name], session.MethodRender) {
			wanted[name] = settings.Integration[name].Binary
		}
	}

	for name, drawing := range w.renderers {
		// Disabled, deleted, no longer answering `render`, or the same
		// display somewhere else on disk — one question, because the answer
		// is the same: this goroutine is not the one to draw with. Closing it
		// ends it; dropping it is what stops it being poked.
		if drawing.binary == wanted[name] {
			continue
		}
		drawing.close()
		delete(w.renderers, name)
		w.logger.Info("no longer rendering", "display", name)
	}

	for name, binary := range wanted {
		if _, have := w.renderers[name]; have {
			continue
		}
		answered := w.answers[name]
		drawing := &renderer{
			name: name, binary: binary, logger: w.logger,
			handingOver: handingOver{
				wakeOn: answered.WakeOn, wantEnded: answered.WantEnded,
				theWorldNow: w.snapshotFor, wake: make(chan struct{}, 1),
			},
		}
		w.renderers[name] = drawing
		go drawing.serve(drawing.paint)
		// Once, now, with nothing having changed: this is the cold path
		// (§A7.6). A display that has just been installed, or a
		// session-watcher that has just started, has a world to draw and no
		// change to be told about.
		drawing.poke()
		w.logger.Info("rendering on demand", "display", name,
			"binary", binary, "wake on", drawing.wakeOn)
	}
}

// drawEverythingAgain asks every display to draw, if anything it cares about
// moved. Nothing here waits.
//
// Both kinds, on one line, which is the point: a display core RUNS and a display
// that CONNECTED are woken by the same event and answer the same question about
// it. All that differs is how the world reaches them — an argument on stdin, or
// a line on a socket.
func (w *Watcher) drawEverythingAgain() {
	for _, drawing := range w.renderers {
		drawing.poke()
	}
	w.subs.PokeEveryone()
}
