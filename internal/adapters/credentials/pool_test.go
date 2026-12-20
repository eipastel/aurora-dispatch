package credentials

import (
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestAcquireSpreadsRunsOverKeys(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := New(time.Minute, c.now)
	p.Add("google", "GEMINI_API_KEY", []string{"k1", "k2", "k3"})
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		c.t = c.t.Add(time.Second)
		l, ok := p.Acquire("google")
		if !ok {
			t.Fatal("no key")
		}
		seen[l.Env()[0]] = true
	}
	if len(seen) != 3 {
		t.Errorf("runs used %d distinct keys, want 3: %v", len(seen), seen)
	}
}

func TestLimitedKeyRestsThenReturns(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := New(time.Minute, c.now)
	p.Add("google", "GEMINI_API_KEY", []string{"k1", "k2"})
	first, _ := p.Acquire("google")
	if !first.ReportLimit() {
		t.Fatal("another key should remain usable")
	}
	second, ok := p.Acquire("google")
	if !ok || second.Env()[0] == first.Env()[0] {
		t.Fatal("limited key must be skipped")
	}
	if second.ReportLimit() {
		t.Fatal("no key should remain")
	}
	if p.Available("google") {
		t.Error("provider must be unavailable when every key is limited")
	}
	if _, ok := p.Acquire("google"); ok {
		t.Error("acquire must fail while every key rests")
	}
	c.t = c.t.Add(2 * time.Minute)
	if !p.Available("google") {
		t.Error("keys must return after the cooldown")
	}
}

func TestAmbientProviderTracksLimitWithoutEnv(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := New(time.Minute, c.now)
	if !p.Available("opencode") {
		t.Fatal("unknown provider starts available")
	}
	l, ok := p.Acquire("opencode")
	if !ok || len(l.Env()) != 0 {
		t.Fatalf("ambient lease = %v, %v", l, ok)
	}
	if l.ReportLimit() {
		t.Error("the only ambient login is limited")
	}
	if p.Available("opencode") {
		t.Error("limited ambient provider must report unavailable")
	}
}

func TestLabelNeverContainsSecret(t *testing.T) {
	p := New(0, nil)
	p.Add("google", "GEMINI_API_KEY", []string{"super-secret-value"})
	l, _ := p.Acquire("google")
	if strings.Contains(l.Label(), "super-secret") {
		t.Errorf("label leaks the key: %s", l.Label())
	}
}
