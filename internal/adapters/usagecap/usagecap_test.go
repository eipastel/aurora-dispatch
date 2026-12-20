package usagecap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeSource struct {
	reading Reading
	err     error
	reads   int
}

func (f *fakeSource) Read(context.Context) (Reading, error) {
	f.reads++
	return f.reading, f.err
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestCapsExceeds(t *testing.T) {
	caps := Caps{SessionPercent: 50, WeeklyPercent: 35}
	tests := []struct {
		name string
		r    Reading
		want string
	}{
		{"under both", Reading{10, 20}, ""},
		{"session reached", Reading{50, 10}, "session"},
		{"weekly reached", Reading{10, 35}, "weekly"},
	}
	for _, tt := range tests {
		got := caps.Exceeds(tt.r)
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: reason = %q, want %q", tt.name, got, tt.want)
		}
	}
	if (Caps{}).Exceeds(Reading{100, 100}) != "" {
		t.Error("zero caps must never block")
	}
}

func TestGuardBlocksWhenCapReached(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	src := &fakeSource{reading: Reading{SessionPercent: 5, WeeklyPercent: 44}}
	g := New(time.Minute, c.now, nil)
	g.Add("claude-friend", Caps{SessionPercent: 50, WeeklyPercent: 35}, src)
	if g.Allowed("claude-friend") {
		t.Fatal("44% weekly is above the 35% cap")
	}
	if !g.Allowed("opencode") {
		t.Error("unguarded providers are always allowed")
	}
	if !strings.Contains(g.Reason("claude-friend"), "weekly") {
		t.Errorf("reason = %q", g.Reason("claude-friend"))
	}
}

func TestGuardCachesAndRefreshes(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	src := &fakeSource{reading: Reading{WeeklyPercent: 10}}
	g := New(time.Minute, c.now, nil)
	g.Add("p", Caps{WeeklyPercent: 35}, src)
	g.Allowed("p")
	g.Allowed("p")
	if src.reads != 1 {
		t.Errorf("reads = %d, want 1 within the ttl", src.reads)
	}
	c.t = c.t.Add(2 * time.Minute)
	src.reading = Reading{WeeklyPercent: 36}
	if g.Allowed("p") || src.reads != 2 {
		t.Errorf("stale reading must be refreshed: allowed, reads=%d", src.reads)
	}
}

func TestGuardFailsClosedWhenUsageUnknown(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	src := &fakeSource{err: errors.New("login expired")}
	g := New(time.Minute, c.now, nil)
	g.Add("p", Caps{WeeklyPercent: 35}, src)
	if g.Allowed("p") {
		t.Fatal("a cap that cannot be checked must block the provider")
	}
	g.Allowed("p")
	if src.reads != 1 {
		t.Errorf("a failed read must back off, reads = %d", src.reads)
	}
	c.t = c.t.Add(2 * time.Minute)
	src.err, src.reading = nil, Reading{WeeklyPercent: 1}
	if !g.Allowed("p") {
		t.Error("provider must recover once the usage can be read")
	}
}

func TestObserveEnforcesCapFromRunningWorker(t *testing.T) {
	g := New(time.Hour, nil, nil)
	g.Add("p", Caps{SessionPercent: 50}, &fakeSource{reading: Reading{SessionPercent: 1}})
	if !g.Allowed("p") {
		t.Fatal("starts allowed")
	}
	if reason := g.Observe("p", Reading{SessionPercent: 51}); reason == "" {
		t.Fatal("observed 51% must reach the 50% cap")
	}
	if g.Allowed("p") {
		t.Error("provider must be blocked right after the observation")
	}
}

func TestParseClaudeEvents(t *testing.T) {
	stream := `{"type":"system","subtype":"init"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.02,"status":"allowed"},"seven_day":{"utilization":0.44,"status":"allowed"}}}}
{"type":"result","is_error":false}
`
	r, ok := ParseClaudeEvents(strings.NewReader(stream))
	if !ok || r.SessionPercent != 2 || r.WeeklyPercent != 44 {
		t.Errorf("reading = %+v, ok=%v", r, ok)
	}
	if _, ok := ParseClaudeEvents(strings.NewReader(`{"type":"result"}`)); ok {
		t.Error("a stream without a rate limit event has no reading")
	}
}

func TestCodexSourceReadsLatestSnapshotAndExpiresWindows(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(2000, 0)
	log := `{"payload":{"rate_limits":{"primary":{"used_percent":3.0,"window_minutes":300,"resets_at":3000},"secondary":{"used_percent":7.0,"window_minutes":10080,"resets_at":900}}}}
{"payload":{"rate_limits":{"primary":{"used_percent":40.0,"window_minutes":300,"resets_at":3000},"secondary":{"used_percent":70.0,"window_minutes":10080,"resets_at":5000}}}}
`
	if err := os.WriteFile(filepath.Join(dir, "rollout.jsonl"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := CodexSource{SessionsDir: dir, Now: func() time.Time { return now }}.Read(context.Background())
	if err != nil || r.SessionPercent != 40 || r.WeeklyPercent != 70 {
		t.Fatalf("reading = %+v, err=%v", r, err)
	}
	later := time.Unix(6000, 0)
	r, err = CodexSource{SessionsDir: dir, Now: func() time.Time { return later }}.Read(context.Background())
	if err != nil || r.SessionPercent != 0 || r.WeeklyPercent != 0 {
		t.Errorf("reset windows must read as empty: %+v, err=%v", r, err)
	}
	if _, err := (CodexSource{SessionsDir: t.TempDir()}).Read(context.Background()); err == nil {
		t.Error("no snapshot must be an error so the guard fails closed")
	}
}

func TestCodexProbeSourceUsesLimitMessageAndCachesTheProbe(t *testing.T) {
	runs := 0
	out := `{"type":"error","message":"You've hit your usage limit. try again at 7:25 PM."}`
	c := &clock{t: time.Unix(1000, 0)}
	s := &CodexProbeSource{
		Snapshots: CodexSource{SessionsDir: t.TempDir()},
		Now:       c.now,
		Run:       func(context.Context) ([]byte, error) { runs++; return []byte(out), nil },
	}
	r, err := s.Read(context.Background())
	if err != nil || r.SessionPercent != 100 || r.WeeklyPercent != 100 {
		t.Fatalf("a limit message must read as 100%%: %+v, err=%v", r, err)
	}
	if _, err := s.Read(context.Background()); err != nil || runs != 1 {
		t.Errorf("a fresh probe must be reused, runs = %d, err=%v", runs, err)
	}
	c.t = c.t.Add(DefaultProbeEvery + time.Minute)
	out = `{"type":"turn.completed"}`
	dir := t.TempDir()
	log := `{"payload":{"rate_limits":{"primary":{"used_percent":12.0,"resets_at":99999},"secondary":{"used_percent":30.0,"resets_at":99999}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "r.jsonl"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Snapshots = CodexSource{SessionsDir: dir, Now: c.now}
	r, err = s.Read(context.Background())
	if err != nil || runs != 2 || r.SessionPercent != 12 || r.WeeklyPercent != 30 {
		t.Errorf("after the interval the probe must run again and read the snapshot: %+v runs=%d err=%v", r, runs, err)
	}
}

func TestCodexProbeSourceFailsWithoutSnapshotOrAnswer(t *testing.T) {
	s := &CodexProbeSource{
		Snapshots: CodexSource{SessionsDir: t.TempDir()},
		Run:       func(context.Context) ([]byte, error) { return nil, errors.New("codex not found") },
	}
	if _, err := s.Read(context.Background()); err == nil {
		t.Error("no answer and no snapshot must be an error so the guard fails closed")
	}
}
