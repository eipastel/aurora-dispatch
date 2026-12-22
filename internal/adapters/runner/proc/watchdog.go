package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// ErrStalled is the cancellation cause of a worker that printed nothing for
// too long.
var ErrStalled = errors.New("the worker printed nothing for too long")

// Watchdog cancels the context of a worker whose output goes silent. It uses
// a timer only, so it leaves no goroutine behind.
type Watchdog struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	after  time.Duration
	// timer is nil when the watchdog is disabled.
	timer *time.Timer
}

// Watch derives a context that is cancelled with ErrStalled when nothing is
// read through Reader for the given duration. Zero disables that. Stop must be
// called when the worker ended.
func Watch(parent context.Context, after time.Duration) (context.Context, *Watchdog) {
	ctx, cancel := context.WithCancelCause(parent)
	w := &Watchdog{ctx: ctx, cancel: cancel, after: after}
	if after > 0 {
		w.timer = time.AfterFunc(after, func() { cancel(ErrStalled) })
	}
	return ctx, w
}

// Reader returns r with every byte read from it counted as activity.
func (w *Watchdog) Reader(r io.Reader) io.Reader {
	return activity{reader: r, watchdog: w}
}

// Stop ends the watch and releases the context.
func (w *Watchdog) Stop() {
	if w.timer != nil {
		w.timer.Stop()
	}
	w.cancel(context.Canceled)
}

// Stalled reports whether the watchdog is what cancelled the context.
func (w *Watchdog) Stalled() bool {
	return errors.Is(context.Cause(w.ctx), ErrStalled)
}

// Detail describes a stall for the outcome of the run.
func (w *Watchdog) Detail() string {
	return fmt.Sprintf("worker stopped: no output for %s", w.after)
}

// activity restarts the countdown of the watchdog on every read.
type activity struct {
	reader   io.Reader
	watchdog *Watchdog
}

// Read implements io.Reader.
func (a activity) Read(p []byte) (int, error) {
	n, err := a.reader.Read(p)
	// Only a timer still running is restarted, never a fired or stopped one.
	if t := a.watchdog.timer; n > 0 && t != nil && t.Stop() {
		t.Reset(a.watchdog.after)
	}
	return n, err
}
