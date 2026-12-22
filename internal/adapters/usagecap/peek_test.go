package usagecap

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// cancellableSource blocks until released or cancelled and returns err.
type cancellableSource struct {
	reads   atomic.Int32
	started chan struct{}
	release chan struct{}
	err     error
}

func newCancellableSource() *cancellableSource {
	return &cancellableSource{started: make(chan struct{}, 100), release: make(chan struct{}, 100)}
}

func (s *cancellableSource) Read(ctx context.Context) (Reading, error) {
	s.reads.Add(1)
	s.started <- struct{}{}
	select {
	case <-s.release:
		return Reading{WeeklyPercent: 10}, s.err
	case <-ctx.Done():
		return Reading{}, ctx.Err()
	}
}

// peekClock is a settable time source.
type peekClock struct{ nanos atomic.Int64 }

func (c *peekClock) now() time.Time          { return time.Unix(0, c.nanos.Load()) }
func (c *peekClock) advance(d time.Duration) { c.nanos.Add(int64(d)) }

func TestPeekStartsOneSharedRead(t *testing.T) {
	src := newCancellableSource()
	g := New(time.Hour, nil, nil)
	g.Add("p", Caps{WeeklyPercent: 35}, src)
	first := g.Peek("p")
	if !first.Checking || !first.Unread || first.Known {
		t.Fatalf("first peek = %+v", first)
	}
	<-src.started
	before := runtime.NumGoroutine()
	for range 100 {
		g.Peek("p")
	}
	if n := runtime.NumGoroutine(); n > before+10 {
		t.Errorf("goroutines grew from %d to %d", before, n)
	}
	allowed := make(chan bool)
	go func() { allowed <- g.Allowed("p") }()
	src.release <- struct{}{}
	if !<-allowed {
		t.Error("10% is under the cap")
	}
	g.wg.Wait()
	got := g.Peek("p")
	if got.Checking || got.Unread || !got.Known || got.Reading.WeeklyPercent != 10 || got.Reason != "" {
		t.Errorf("after the read = %+v", got)
	}
	if n := src.reads.Load(); n != 1 {
		t.Errorf("reads = %d, want 1", n)
	}
}

func TestPeekKeepsTheStateWhileRefreshingAndBacksOffAfterFailure(t *testing.T) {
	src := newCancellableSource()
	c := &peekClock{}
	g := New(time.Hour, c.now, nil)
	g.Add("p", Caps{WeeklyPercent: 35}, src)
	src.release <- struct{}{}
	if !g.Allowed("p") {
		t.Fatal("blocked")
	}
	<-src.started
	c.advance(2 * time.Hour)
	src.err = errors.New("boom")
	stale := g.Peek("p")
	if !stale.Checking || !stale.Known || stale.Unread || stale.Reading.WeeklyPercent != 10 {
		t.Errorf("stale peek = %+v", stale)
	}
	src.release <- struct{}{}
	<-src.started
	g.wg.Wait()
	if got := g.Peek("p"); got.Checking || got.Reason == "" {
		t.Errorf("after the failure = %+v", got)
	}
	c.advance(failureBackoff)
	retry := g.Peek("p")
	if !retry.Checking || retry.Reason == "" {
		t.Errorf("retry after backoff = %+v", retry)
	}
	<-src.started
	src.release <- struct{}{}
	g.wg.Wait()
	if n := src.reads.Load(); n != 3 {
		t.Errorf("reads = %d, want 3", n)
	}
}

func TestCloseCancelsBackgroundReadsQuietly(t *testing.T) {
	var logs bytes.Buffer
	src := newCancellableSource()
	g := New(time.Hour, nil, slog.New(slog.NewTextHandler(&logs, nil)))
	g.Add("p", Caps{WeeklyPercent: 35}, src)
	g.Peek("p")
	<-src.started
	g.Close()
	if logs.Len() != 0 {
		t.Errorf("logged: %s", logs.String())
	}
	if got := g.Peek("p"); got.Checking || !got.Unread || got.Reason != "" {
		t.Errorf("after close = %+v", got)
	}
	g.Close()
	if n := src.reads.Load(); n != 1 {
		t.Errorf("reads = %d, want 1", n)
	}
}

func TestPeekWithoutACap(t *testing.T) {
	g := New(0, nil, nil)
	if got := g.Peek("free"); got != (View{}) {
		t.Errorf("peek = %+v", got)
	}
}
