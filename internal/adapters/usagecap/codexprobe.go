package usagecap

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

// DefaultProbeEvery is how often CodexProbeSource spends a request to
// refresh the usage of the ChatGPT account.
const DefaultProbeEvery = 30 * time.Minute

// CodexProbeSource reads the usage of a ChatGPT subscription the way the
// Codex CLI itself learns it: by running one tiny request. The CLI writes
// the account windows into its session log, which Snapshots reads. The
// snapshot alone goes stale, because only the Codex CLI updates it while
// other tools (opencode workers, the ChatGPT app) use the same account.
// When the account is already at its limit the CLI says so and no snapshot
// is written, so that answer counts as 100%. The login file is never opened.
type CodexProbeSource struct {
	// Binary is the codex executable, default "codex".
	Binary string
	// Every is how long a probe result is reused, default DefaultProbeEvery.
	Every time.Duration
	// Snapshots reads the log the probe leaves behind.
	Snapshots CodexSource
	// Now is the clock, default time.Now.
	Now func() time.Time
	// Run executes the probe and returns its output; default runs Binary.
	// It exists so tests need no real CLI.
	Run func(ctx context.Context) ([]byte, error)

	mu   sync.Mutex
	last Reading
	at   time.Time
	ok   bool
}

// Read implements Source.
func (s *CodexProbeSource) Read(ctx context.Context) (Reading, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	every := s.Every
	if every <= 0 {
		every = DefaultProbeEvery
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ok && now().Sub(s.at) < every {
		return s.last, nil
	}
	run := s.Run
	if run == nil {
		run = s.runBinary
	}
	out, runErr := run(ctx)
	var reading Reading
	switch {
	case HitCodexLimit(out):
		reading = Reading{SessionPercent: 100, WeeklyPercent: 100}
	default:
		r, err := s.Snapshots.Read(ctx)
		if err != nil {
			if runErr != nil {
				return Reading{}, errors.New("codex usage probe failed: " + runErr.Error())
			}
			return Reading{}, err
		}
		reading = r
	}
	s.last, s.at, s.ok = reading, now(), true
	return reading, nil
}

// runBinary runs one tiny read-only request from an empty temp directory.
func (s *CodexProbeSource) runBinary(ctx context.Context) ([]byte, error) {
	bin := s.Binary
	if bin == "" {
		bin = "codex"
	}
	dir, err := os.MkdirTemp("", "aurora-codex-probe-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.CommandContext(ctx, bin, "exec", "--json", "--skip-git-repo-check", "-s", "read-only", "-C", dir, "Reply ok")
	cmd.Dir = dir
	cmd.WaitDelay = pipeWait
	return cmd.Output()
}

// HitCodexLimit reports whether the Codex CLI output says the account is out
// of usage.
func HitCodexLimit(out []byte) bool {
	return bytes.Contains(bytes.ToLower(out), []byte("hit your usage limit"))
}
