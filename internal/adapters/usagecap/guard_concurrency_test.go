package usagecap

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// gatedSource blocks every read until released, like a slow paid probe.
type gatedSource struct {
	reads   atomic.Int32
	started chan struct{}
	release chan struct{}
}

func newGatedSource() *gatedSource {
	return &gatedSource{started: make(chan struct{}, 100), release: make(chan struct{})}
}

func (s *gatedSource) Read(context.Context) (Reading, error) {
	s.reads.Add(1)
	s.started <- struct{}{}
	<-s.release
	return Reading{WeeklyPercent: 10}, nil
}

func TestGuardConcurrentCallersShareOneRead(t *testing.T) {
	slow := newGatedSource()
	g := New(time.Hour, nil, nil)
	g.Add("slow", Caps{WeeklyPercent: 35}, slow)
	g.Add("other", Caps{WeeklyPercent: 35}, &fakeSource{})
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !g.Allowed("slow") {
				t.Error("10% weekly is under the cap")
			}
		}()
	}
	<-slow.started
	// Another account is not held up by the read in progress.
	if !g.Allowed("other") {
		t.Error("other account blocked")
	}
	time.Sleep(50 * time.Millisecond) // let the callers pile up
	close(slow.release)
	wg.Wait()
	if n := slow.reads.Load(); n != 1 {
		t.Errorf("reads = %d, want 1", n)
	}
}

func TestGuardWaitForASharedReadHonoursContext(t *testing.T) {
	slow := newGatedSource()
	g := New(time.Hour, nil, nil)
	g.Add("slow", Caps{WeeklyPercent: 35}, slow)
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.Allowed("slow")
	}()
	<-slow.started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.refresh(ctx, "slow", g.entries["slow"]); err == nil {
		t.Error("a cancelled caller must stop waiting")
	}
	close(slow.release)
	<-done
}
