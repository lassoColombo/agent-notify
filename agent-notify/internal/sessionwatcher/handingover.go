package sessionwatcher

import (
	"sync/atomic"

	"github.com/lassoColombo/agent-notify/session"
)

// What a display core RUNS and a display that CONNECTED have in common, which
// turns out to be everything except the last step.
//
// Both are woken by the same event and both answer the same question about it:
// against what I was last shown, is there a world here worth handing over? All
// that differs is how it reaches them — a fork with the view on stdin, or a
// line on a socket — so that is all either of them says for itself.
//
// It was written out twice until it was not, and the two copies had already
// drifted: a display woken by a prune found every record it held identical to
// the one it was given and drew nothing, so a bar kept the row of an agent
// that had finished ten minutes ago. Fixing that meant editing both.

// handingOver is the one slot in front of one display, and what that display
// was last shown.
type handingOver struct {
	// wakeOn and wantEnded are what this display asked for: the record fields
	// worth waking it for, and whether ended sessions are in the world it is
	// given (R23, D-26).
	wakeOn    []string
	wantEnded bool

	// theWorldNow is the session-watcher's snapshot, asked for at the moment
	// of handing over rather than carried in: one that has been waiting behind
	// a wedged tool or a slow reader should carry what is true now, not what
	// was true when it was asked for.
	theWorldNow func(wantEnded bool) []session.Record

	// wake holds at most one. That single slot is both halves of the problem:
	// it COALESCES, because every hand-over carries the whole world and a
	// waiting one is therefore never worth keeping beside a newer one; and it
	// SERIALISES, because the loop reading it hands over one at a time, and
	// two `zellij action rename-pane` in flight together is how a pane ends up
	// wearing the wrong name.
	wake chan struct{}

	// shown is what this display was last handed. It answers "what changed"
	// for one core RUNS, which is a fresh process that remembers nothing, and
	// only "is this worth writing" for one on the socket, which keeps a
	// [session.LastShown] of its own — that type says why.
	shown session.LastShown

	stopped atomic.Bool
}

// poke asks for a hand-over, and never waits for one.
//
// Called from the sweep, so it must not block on anything: a display whose
// tool is wedged, or whose reader has stopped reading, is a display that
// misses worlds, never a session-watcher that stops reconciling (R13). One
// already waiting is left alone, because it will read the same world this one
// would have.
func (h *handingOver) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// serve hands the world over whenever it is poked, one at a time, until hand
// says the far end has gone or this is closed.
func (h *handingOver) serve(hand func(session.View) bool) {
	for range h.wake {
		if h.stopped.Load() {
			return
		}
		first := !h.shown.HasSeenAView()
		changed, departed := h.shown.Replace(h.theWorldNow(h.wantEnded), h.wakeOn)
		if !first && len(changed) == 0 && !departed {
			// Nothing this display asked about moved, and nothing left. This
			// is where `wake_on` earns its keep: it used to save a write to a
			// socket somebody was already listening on, and it saves a whole
			// process now.
			continue
		}
		if !hand(h.shown.ViewOf(changed)) {
			return
		}
	}
}

// close ends the goroutine, and says whether this was the first close — so
// that a caller with something of its own to shut does it once.
//
// The poke is what delivers the news: the loop is asleep on the slot, and
// filling it is the only thing that wakes it.
func (h *handingOver) close() bool {
	if !h.stopped.CompareAndSwap(false, true) {
		return false
	}
	h.poke()
	return true
}
