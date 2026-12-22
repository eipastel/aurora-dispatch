package proc

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// trickle yields one byte per read, slowly.
type trickle struct{ pause time.Duration }

func (s trickle) Read(p []byte) (int, error) {
	time.Sleep(s.pause)
	p[0] = '.'
	return 1, nil
}

func TestWatchdogCancelsASilentWorker(t *testing.T) {
	ctx, w := Watch(context.Background(), 50*time.Millisecond)
	defer w.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("silence did not cancel the context")
	}
	if !errors.Is(context.Cause(ctx), ErrStalled) || !w.Stalled() {
		t.Errorf("cause = %v", context.Cause(ctx))
	}
	if got := w.Detail(); got != "worker stopped: no output for 50ms" {
		t.Errorf("detail = %q", got)
	}
}

func TestWatchdogKeepsASteadyWorker(t *testing.T) {
	ctx, w := Watch(context.Background(), time.Second)
	defer w.Stop()
	r := w.Reader(trickle{pause: 50 * time.Millisecond})
	for started := time.Now(); time.Since(started) < 2*time.Second; {
		if _, err := io.ReadFull(r, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
	}
	if ctx.Err() != nil {
		t.Errorf("cancelled despite output: %v", context.Cause(ctx))
	}
}

func TestDisabledWatchdogNeverFires(t *testing.T) {
	ctx, w := Watch(context.Background(), 0)
	defer w.Stop()
	if _, err := w.Reader(trickle{}).Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if ctx.Err() != nil || w.Stalled() {
		t.Errorf("disabled watchdog cancelled: %v", context.Cause(ctx))
	}
}

func TestCancelOfTheParentIsNotAStall(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	ctx, w := Watch(parent, time.Minute)
	defer w.Stop()
	cancel()
	<-ctx.Done()
	if w.Stalled() {
		t.Errorf("cause = %v", context.Cause(ctx))
	}
}
