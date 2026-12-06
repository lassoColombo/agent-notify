// Package sessionwatcher is the one long-lived process: it watches agents for
// death, sweeps up behind them, and runs the displays.
package sessionwatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lassoColombo/agent-notify/internal/containers"
	"github.com/lassoColombo/agent-notify/internal/core"
	"github.com/lassoColombo/agent-notify/internal/handshake"
	"github.com/lassoColombo/agent-notify/internal/onewatcher"
	"github.com/lassoColombo/agent-notify/internal/onpath"
	"github.com/lassoColombo/agent-notify/internal/paths"
	"github.com/lassoColombo/agent-notify/internal/process"
	"github.com/lassoColombo/agent-notify/internal/storewatch"
	"github.com/lassoColombo/agent-notify/session"
)

// SweepInterval is the safety net behind the exit and store watches: the
// longest a session that died without saying so can sit in the store looking
// alive. A var so a test can shorten it.
var SweepInterval = 5 * time.Second

// interpretTimeout bounds one `interpret-environment`, which may talk to the
// tool it is asking about (§A11.1).
const interpretTimeout = 5 * time.Second

// recentlyEnded bounds the ended sessions a renderer is handed. A display
// wants an ended record to give a pane back (D-26), on the next render or on
// the first one after a restart; it never wants the week retention keeps,
// read and diffed on every wake (D-106). The store skips what was filed
// earlier before reading it (D-113). The cold read is unbounded: a picker
// offers everything retained.
const recentlyEnded = time.Hour

// pruneInterval is how often what has outlived keep-ended-sessions is
// forgotten. Retention is days, so an hour loses nothing, and pruning lists
// and reads the whole of ended/, which the sweep must not do every five
// seconds (D-112).
const pruneInterval = time.Hour

// Watcher is the one long-lived process: it watches agents for death, derives
// coordinates from what the hook captured, and runs displays when the store
// moves.
type Watcher struct {
	opened *core.Core
	held   *onewatcher.Lock
	exits  *Exits
	store  *storewatch.Watch
	logger *slog.Logger

	// answers is what each integration said to `capabilities`, asked at
	// startup and on reload; unanswered is why one did not say. Both are the
	// loop's alone, as is asked.
	answers    map[string]session.Capabilities
	unanswered map[string]string
	// asked is whatIsInstalled as it was when the answers were taken. The
	// sweep compares it, and a difference is a reload (D-105).
	asked string

	// mu guards what the deriving goroutine shares with the loop.
	mu sync.Mutex
	// refused counts how often a container failed to interpret one capture,
	// so that a broken one stops being run every sweep. Keyed on the
	// capture and not the session: a session back in a new process has a
	// new capture, and failures against the old pane say nothing about the
	// new one (D-109). Cleared on reload.
	refused map[string]int
	// containers is `containers` resolved against those answers, which
	// is the one piece of configuration the deriving goroutine reads.
	containers []containers.Container

	// renderers is one per display core runs, for as long as it is
	// configured; rendering is how Run waits for the last render to finish
	// before the process goes (D-111).
	renderers map[string]*renderer
	rendering sync.WaitGroup

	// derivations is how reconcile asks the deriving goroutine to look at
	// toDerive, the world the loop last read; one pending ask is enough, as
	// with woken, and the goroutine takes the newest when it gets there.
	derivations chan struct{}
	toDerive    []session.Record
}

// Start takes the lock and opens the watches. Losing the race for the lock is
// not a failure: anyone may start a session-watcher (§A9.2).
func Start(layout paths.Layout, toTerminal bool) (*Watcher, error) {
	// The directories first, because the lock lives in one of them: on a
	// fresh root `watcher run` otherwise fails to open a lock file in a
	// directory nothing has created yet.
	if err := layout.Create(); err != nil {
		return nil, err
	}
	held, err := onewatcher.Take(layout)
	if err != nil {
		return nil, err
	}

	opened, err := core.OpenAt(layout, "session-watcher")
	if err != nil {
		held.Release()
		return nil, err
	}
	logger := opened.Logger
	if toTerminal {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}

	exits, err := WatchExits()
	if err != nil {
		opened.Close()
		held.Release()
		return nil, err
	}
	store, err := storewatch.Directories(layout.Sessions(), layout.Ended())
	if err != nil {
		exits.Close()
		opened.Close()
		held.Release()
		return nil, err
	}

	return &Watcher{
		opened: opened, held: held, exits: exits, store: store, logger: logger,
	}, nil
}

// Run is the loop. It returns when the context is cancelled, a signal says
// so, or the state directory is gone.
func (w *Watcher) Run(ctx context.Context) error {
	defer w.close()

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)

	w.logger.Info("session-watcher started",
		"pid", os.Getpid(), "version", session.Version,
		"state", w.opened.Layout.State, "runtime", w.opened.Layout.Runtime)

	w.askWhatEachIntegrationAnswers()
	w.resolveContainers()
	// Waited for before close, as derivation is below: a render in flight
	// when the watcher stops finishes before the process goes, so a restart
	// cannot have the old watcher's last render land after the new one's
	// first draw (D-111).
	defer w.rendering.Wait()
	w.startRenderers(ctx)
	// The answers are a property of the programs on disk, asked here and on
	// reload, so the report is written at those two moments and no other.
	w.writeReport()

	// Interpretation talks to the tool under its own timeout (D-38), so it
	// runs beside the loop rather than on it: an exit or a store wake is never
	// queued behind a slow tool. What it derives it writes through the store, and
	// that write wakes the loop, which draws (D-91).
	w.derivations = make(chan struct{}, 1)
	var deriving sync.WaitGroup
	deriving.Add(1)
	go func() {
		defer deriving.Done()
		w.deriveWhenAsked(ctx)
	}()
	defer deriving.Wait()
	// Deferred after the two waits so that it runs before them: a return no
	// signal caused — the state directory gone — has to cancel the goroutines
	// first, or the waits never end.
	defer stop()

	// Reconciling from the store at startup is what makes every missed wake-up
	// harmless (§A9.1, R4). Pruning first, so the draw shows the departures.
	w.prune()
	w.reconcile("startup")

	// One pending wake is enough: reconcile reads the whole store whatever
	// woke it, so wakes that arrive while it runs collapse into one more.
	woken := make(chan string, 1)
	go w.listenForStoreChanges(ctx, woken)
	go w.listenForExits(ctx, woken)

	tick := time.NewTicker(SweepInterval)
	defer tick.Stop()
	forget := time.NewTicker(pruneInterval)
	defer forget.Stop()

	for {
		select {
		case <-ctx.Done():
			w.logger.Info("session-watcher stopping")
			return nil
		case <-reload:
			w.reloadConfiguration(ctx)
		case why := <-woken:
			w.reconcile(why)
		case <-forget.C:
			w.prune()
			w.reconcile("prune")
		case <-tick.C:
			if w.worldIsGone() {
				w.logger.Info("the state directory is gone; nothing left to watch",
					"state", w.opened.Layout.State)
				return nil
			}
			if w.whatIsInstalledMoved() {
				w.reloadConfiguration(ctx)
			}
			w.reconcile("sweep")
		}
	}
}

func (w *Watcher) listenForStoreChanges(ctx context.Context, woken chan<- string) {
	for ctx.Err() == nil {
		if w.store.Changed(time.Second) {
			select {
			case woken <- "store":
			default:
			}
		}
	}
}

func (w *Watcher) listenForExits(ctx context.Context, woken chan<- string) {
	for ctx.Err() == nil {
		gone, err := w.exits.WhichPidsExited(time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.Warn("the exit queue", "problem", err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if len(gone) == 0 {
			continue
		}
		w.logger.Debug("a watched process exited", "pids", gone)
		select {
		case woken <- "exit":
		default:
		}
	}
}

// reconcile is the whole of the watcher's work: read the store, watch what is
// alive, end what is provably gone, draw. It is the same function whatever
// woke it, because the store is the truth (R4). A record it writes itself
// wakes it once more, and that pass finds nothing to do.
func (w *Watcher) reconcile(why string) {
	w.logger.Debug("reconciling", "why", why)

	// One read and one judgement per wake, however many displays there are:
	// the same read `list` and the SDK make, so every display is handed the
	// world they would have read (D-92). Ended sessions come too when one
	// display asked for them; the others drop them as they render.
	wantEnded := false
	for _, drawing := range w.renderers {
		// Read without the renderer's lock: this goroutine is the one that
		// moves it, in startRenderers.
		wantEnded = wantEnded || drawing.asked.WantEnded
	}
	// One not yet filed has no ended_at and is in sessions/, so the bound
	// never touches it: it is what the next wake hands over as filed.
	world, ended := w.opened.WhatIsRunningAndWhatEnded(wantEnded, time.Now().UTC().Add(-recentlyEnded))

	// Derivation is asked for, not waited for, and is handed this read rather
	// than making its own; what it finds comes back as a store wake.
	w.mu.Lock()
	w.toDerive = world
	w.mu.Unlock()
	select {
	case w.derivations <- struct{}{}:
	default:
	}

	for _, record := range world {
		if record.Kernel != session.Ended && record.Process.PID > 0 {
			// A pid that has already gone fails to register, and the sweep
			// judges it anyway (R5).
			_ = w.exits.Watch(record.Process.PID)
		}
	}

	for _, end := range ended {
		w.end(end)
	}

	// Once, at the end: every display is handed the whole world and decides
	// for itself whether anything it watches moved. The world already says
	// `ended` where the store is about to, so the write above costs one
	// more pass that finds nothing to draw.
	w.drawEverythingAgain(world)
}

// askWhatEachIntegrationAnswers is the handshake, at startup and on reload:
// what came back is logged and kept for the renderers, the containers and the
// report. A mistake in the configuration is logged here too, once an ask.
func (w *Watcher) askWhatEachIntegrationAnswers() {
	settings := &w.opened.Settings
	// One look at PATH is both the fingerprint and the names asked, and it is
	// taken before the ask, so a program replaced while the ask runs — `make
	// install` writes six of them — is seen to have moved on the next sweep
	// and asked again (D-111).
	found := onpath.Integrations()
	installed := slices.Sorted(maps.Keys(found))
	asked := whatIsInstalled(w.opened.Layout, found)
	for _, problem := range settings.WrittenAndNotOnPath(w.opened.Layout.ConfigFile, installed) {
		w.logger.Warn("configuration", "problem", problem.Error())
	}
	enabled := settings.Enabled(installed)
	answers, unanswered := handshake.Ask(enabled)

	for _, name := range enabled {
		if problem, failed := unanswered[name]; failed {
			w.logger.Warn("an integration did not say what it answers",
				"integration", name, "problem", problem,
				"until", "it is fixed and `agent-notify watcher reload` is run")
			continue
		}
		w.logger.Debug("asked what it answers", "integration", name,
			"methods", answers[name].Methods, "version", answers[name].Version)
	}

	w.answers, w.unanswered, w.asked = answers, unanswered, asked
}

// whatIsInstalled is the configuration file and every agent-notify-<name>
// found on PATH, each with when it was last written, as one string to
// compare. It is what the answers are a property of: a program rebuilt,
// installed or removed, or an opinion changed, is a different answer (D-105).
func whatIsInstalled(layout paths.Layout, integrations map[string]string) string {
	var seen []string
	if info, err := os.Stat(layout.ConfigFile); err == nil {
		seen = append(seen, layout.ConfigFile+"@"+info.ModTime().String())
	}
	for _, found := range integrations {
		if info, err := os.Stat(found); err == nil {
			seen = append(seen, found+"@"+info.ModTime().String())
		}
	}
	// A map has no order, and this is compared as a string.
	slices.Sort(seen)
	return strings.Join(seen, "\n")
}

// whatIsInstalledMoved is the sweep's question: is what is on disk still what
// the answers were taken from? It costs one directory read per PATH entry and
// one stat per integration, which makes `watcher reload` something nobody has
// to know about.
func (w *Watcher) whatIsInstalledMoved() bool {
	return whatIsInstalled(w.opened.Layout, onpath.Integrations()) != w.asked
}

// writeReport files what was answered where `doctor` and a focus read it.
func (w *Watcher) writeReport() {
	handshake.Write(w.opened.Layout, w.answers, w.unanswered)
}

// resolveContainers reads `containers` against what each integration
// answered, once per ask, so the deriving goroutine never touches Settings.
func (w *Watcher) resolveContainers() {
	configured, problems := containers.Configured(w.opened.Settings, w.answers)
	for _, problem := range problems {
		w.logger.Warn("configuration", "problem", problem.Error())
	}
	w.mu.Lock()
	w.containers = configured
	w.mu.Unlock()
}

// deriveWhenAsked is the deriving goroutine: each ask is one derive over the
// world the loop read. A newer ask that arrives while it works waits in the
// channel with the newer world behind it, so a capture written mid-derive is
// seen next time.
func (w *Watcher) deriveWhenAsked(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.derivations:
			w.mu.Lock()
			world := w.toDerive
			w.mu.Unlock()
			w.derive(world)
		}
	}
}

// derive runs each container's `interpret-environment` on what the hook
// captured, here rather than in the hook because this half talks to the tool
// (D-27). A container is asked once per session per capture: replacing a
// capture voids what was derived from it (§A7.4.1).
func (w *Watcher) derive(world []session.Record) {
	w.mu.Lock()
	configured := w.containers
	w.mu.Unlock()

	for _, record := range world {
		if !record.Kernel.Live() {
			// Ended sessions ride along when a display asked for them, and a
			// dead agent the judgement just corrected is about to be filed:
			// neither is worth asking a container about.
			continue
		}
		for _, one := range configured {
			// An empty capture is still asked about: a container may place by
			// the chain alone, and one with nothing to go on answers `null`,
			// which is stored and asked about never again (D-135).
			captured, present := record.CapturedContext.By[one.Name]
			if !present {
				continue
			}
			if _, already := record.DerivedContext[one.Name]; already {
				continue
			}
			if w.gaveUpOn(record, one.Name) {
				continue
			}
			if !slices.Contains(one.Methods, session.MethodInterpret) {
				continue
			}
			// The world was read before this goroutine's own last write could
			// land, so the store is asked whether it already holds the answer:
			// a container is asked once per capture, not once per wake that
			// raced it.
			if current, found, err := w.opened.Store.Read(record.Key); err == nil && found {
				if _, already := current.DerivedContext[one.Name]; already {
					continue
				}
			}

			coordinates, err := containers.Interpret(one, record.CapturedContext, interpretTimeout)
			if err != nil {
				failures := w.giveUpOn(record, one.Name)
				level := w.logger.Warn
				if failures >= attemptsBeforeGivingUp {
					level = w.logger.Error
				}
				level("interpret-environment", "container", one.Name,
					"session", record.Key.String(), "attempt", failures,
					"giving up after", attemptsBeforeGivingUp, "problem", err.Error())
				continue
			}

			_, err = w.opened.Store.Update(record.Key, time.Now().UTC(),
				func(previous session.Record) session.Record {
					next := previous.Clone()
					// A capture replaced while this ran must not get the old
					// one's coordinates.
					if !bytes.Equal(next.CapturedContext.By[one.Name], captured) {
						return previous
					}
					if next.DerivedContext == nil {
						next.DerivedContext = map[string]json.RawMessage{}
					}
					next.DerivedContext[one.Name] = coordinates
					return next
				})
			if err != nil {
				w.logger.Warn("recording coordinates",
					"container", one.Name, "session", record.Key.String(), "problem", err.Error())
				continue
			}
			w.logger.Info("placed", "container", one.Name, "session", record.Key.String())
		}
	}
}

// attemptsBeforeGivingUp is small and not one: the first failure is usually
// the session-watcher asking a multiplexer about a pane a moment before it exists.
const attemptsBeforeGivingUp = 3

// oneCapture names what a container was asked to interpret: this session's
// capture, which `captured_at` dates once per capture and a top-up leaves
// alone (D-90).
func oneCapture(record session.Record, container string) string {
	return record.Key.String() + "\x00" + container + "\x00" +
		record.CapturedContext.CapturedAt.Format(time.RFC3339Nano)
}

func (w *Watcher) gaveUpOn(record session.Record, container string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.refused[oneCapture(record, container)] >= attemptsBeforeGivingUp
}

func (w *Watcher) giveUpOn(record session.Record, container string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refused == nil {
		w.refused = map[string]int{}
	}
	key := oneCapture(record, container)
	w.refused[key]++
	return w.refused[key]
}

// end files a session that stopped without saying so, through the same
// reducer as everything else (D-8).
func (w *Watcher) end(ending process.Ending) {
	written, err := w.opened.Store.Apply(session.Report{
		Key:    ending.Key,
		Event:  session.SessionEnded,
		Detail: ending.Detail,
	}, time.Now().UTC())
	if err != nil {
		w.logger.Warn("cannot end a session that has gone",
			"session", ending.Key.String(), "problem", err.Error())
		return
	}
	w.logger.Info("ended a session nobody announced",
		"session", ending.Key.String(), "why", ending.Detail, "sequence", written.Sequence)
}

// prune forgets what has outlived keep-ended-sessions: at startup and once
// an hour, each followed by a reconcile whose draw shows the departures.
func (w *Watcher) prune() {
	removed, err := w.opened.Store.ForgetWhatIsTooOld(time.Now().UTC())
	if err != nil {
		w.logger.Warn("pruning", "problem", err.Error())
	}
	for _, key := range removed {
		w.logger.Info("forgot an ended session past its welcome", "session", key.String())
	}
}

// reloadConfiguration re-reads the file, asks every integration again, and
// retries anything that had failed: on SIGHUP, and on the sweep that finds
// the file or PATH moved (D-105).
func (w *Watcher) reloadConfiguration(ctx context.Context) {
	for _, problem := range w.opened.Reload() {
		w.logger.Warn("configuration", "problem", problem.Error())
	}

	w.askWhatEachIntegrationAnswers()
	w.mu.Lock()
	w.refused = nil
	w.mu.Unlock()
	w.resolveContainers()
	w.startRenderers(ctx)

	w.writeReport()
	w.logger.Info("configuration re-read")
	// Retention may have shortened, and is applied now rather than at the
	// hour (D-117); the draw that follows shows the departures. A display
	// started just now has a world to draw and no change to be told about:
	// the cold path (§A7.6).
	w.prune()
	w.reconcile("reload")
}

func (w *Watcher) close() {
	if w.store != nil {
		_ = w.store.Close()
	}
	if w.exits != nil {
		_ = w.exits.Close()
	}
	if w.opened != nil {
		w.opened.Close()
	}
	if w.held != nil {
		_ = w.held.Release()
	}
}

// worldIsGone reports that the state directory has been removed under us, the
// one condition that ends this process without being asked.
func (w *Watcher) worldIsGone() bool {
	_, err := os.Stat(w.opened.Layout.Sessions())
	return os.IsNotExist(err)
}
