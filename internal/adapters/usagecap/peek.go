package usagecap

import "context"

// View is what is known about a provider without waiting for a read.
type View struct {
	// Reading is the last usage read, meaningful when Known.
	Reading Reading
	// Known tells whether a reading exists.
	Known bool
	// Reason is why the provider is blocked, "" when it is not.
	Reason string
	// Unread means the capped account was never read and no read has failed,
	// so it is neither known to be usable nor to be blocked.
	Unread bool
	// Checking means a read is in progress or was just started.
	Checking bool
}

// Peek returns the last known state of a provider at once. When the cached
// reading is not fresh it starts one background read, which shares the turn
// of Allowed. It is for listings only: whoever decides to use a provider must
// ask Allowed.
func (g *Guard) Peek(provider string) View {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.entries[provider]
	if !ok {
		return View{}
	}
	stale := !g.freshLocked(e)
	if stale && !e.pending && !e.inflight && !g.closed {
		e.pending = true
		// Add happens under mu and before closed is set, so never during Wait.
		g.wg.Add(1)
		go g.readInBackground(provider, e)
	}
	return View{
		Reading: e.reading, Known: e.known, Reason: e.reason,
		Unread:   !e.known && !e.failed,
		Checking: e.inflight || (e.pending && stale),
	}
}

// Close cancels the background reads and waits for them. No background read
// starts afterwards.
func (g *Guard) Close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.cancel()
	g.wg.Wait()
}

// readInBackground refreshes one provider on behalf of Peek.
func (g *Guard) readInBackground(provider string, e *entry) {
	defer g.wg.Done()
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		e.pending = false
	}()
	select {
	case e.turn <- struct{}{}:
	case <-g.ctx.Done():
		return
	}
	defer func() { <-e.turn }()
	if g.ctx.Err() != nil || g.fresh(e) {
		return
	}
	// The bound starts with the read, not with the wait for the turn.
	ctx, cancel := context.WithTimeout(g.ctx, readTimeout)
	defer cancel()
	g.read(ctx, provider, e)
}
