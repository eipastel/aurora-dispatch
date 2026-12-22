package usagecap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// pipeWait bounds how long a finished or killed probe waits for processes it
// started to release its output, so a cancelled read always returns.
const pipeWait = 5 * time.Second

// ClaudeSource reads the usage of a Claude subscription by running one tiny
// request on that account: the CLI reports the account windows in its event
// stream. The login stays inside the CLI's own config directory; this code
// never opens it.
type ClaudeSource struct {
	// Binary is the claude executable, default "claude".
	Binary string
	// ConfigDir is the CLAUDE_CONFIG_DIR of the account; empty means the
	// default login.
	ConfigDir string
	// Model is the model of the probe request; empty means the account's
	// own default model. No model is built in.
	Model string
}

// Read implements Source.
func (s ClaudeSource) Read(ctx context.Context) (Reading, error) {
	bin := s.Binary
	if bin == "" {
		bin = "claude"
	}
	args := []string{"-p", ".", "--output-format", "stream-json", "--verbose", "--no-session-persistence"}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	args = append(args, "--system-prompt", ".", "--tools", "",
		"--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands")
	cmd := exec.CommandContext(ctx, bin, args...)
	// Run from the temp directory so no project is touched.
	cmd.Dir = os.TempDir()
	cmd.WaitDelay = pipeWait
	cmd.Env = os.Environ()
	if s.ConfigDir != "" {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+s.ConfigDir)
	}
	out, err := cmd.Output()
	if r, ok := ParseClaudeEvents(bytes.NewReader(out)); ok {
		return r, nil
	}
	if err != nil {
		return Reading{}, fmt.Errorf("claude usage probe failed: %w", err)
	}
	return Reading{}, errors.New("claude usage probe returned no rate limit data")
}

// claudeEvent is the part of a stream-json event this package reads.
type claudeEvent struct {
	Type string `json:"type"`
	Info struct {
		Windows map[string]struct {
			Utilization float64 `json:"utilization"`
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
}

// ParseClaudeEvents extracts the account windows from a stream-json event
// stream; the last rate_limit_event wins. Utilization is a fraction.
func ParseClaudeEvents(r io.Reader) (Reading, bool) {
	var out Reading
	found := false
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var ev claudeEvent
		if json.Unmarshal(scanner.Bytes(), &ev) != nil || ev.Type != "rate_limit_event" {
			continue
		}
		five, ok5 := ev.Info.Windows["five_hour"]
		seven, ok7 := ev.Info.Windows["seven_day"]
		if !ok5 && !ok7 {
			continue
		}
		out = Reading{SessionPercent: five.Utilization * 100, WeeklyPercent: seven.Utilization * 100}
		found = true
	}
	return out, found
}

// CodexSource reads the usage of a ChatGPT subscription from the rate limit
// snapshots the Codex CLI writes into its session logs. It never opens the
// login file. The snapshot only changes when Codex runs, so a window whose
// reset time has passed counts as empty.
type CodexSource struct {
	// SessionsDir is the Codex sessions directory, default ~/.codex/sessions.
	SessionsDir string
	// Now is the clock, default time.Now.
	Now func() time.Time
}

// Read implements Source.
func (s CodexSource) Read(_ context.Context) (Reading, error) {
	dir := s.SessionsDir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Reading{}, err
		}
		dir = filepath.Join(home, ".codex", "sessions")
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	files, err := recentFiles(dir, 8)
	if err != nil {
		return Reading{}, fmt.Errorf("codex sessions: %w", err)
	}
	for _, f := range files {
		if r, ok := lastCodexSnapshot(f, now()); ok {
			return r, nil
		}
	}
	return Reading{}, errors.New("no Codex rate limit snapshot found")
}

// recentFiles returns the newest jsonl files under dir, newest first.
func recentFiles(dir string, limit int) ([]string, error) {
	type item struct {
		path string
		mod  time.Time
	}
	var items []item
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return err
		}
		if info, ierr := d.Info(); ierr == nil {
			items = append(items, item{p, info.ModTime()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	var out []string
	for i := 0; i < len(items) && i < limit; i++ {
		out = append(out, items[i].path)
	}
	return out, nil
}

// codexLine is the part of a Codex log line this package reads.
type codexLine struct {
	Payload struct {
		RateLimits struct {
			Primary   *codexWindow `json:"primary"`
			Secondary *codexWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

// codexWindow is one Codex rate limit window.
type codexWindow struct {
	UsedPercent float64 `json:"used_percent"`
	ResetsAt    int64   `json:"resets_at"`
}

// percentAt returns the window usage, zero once the window has reset.
func (w *codexWindow) percentAt(now time.Time) float64 {
	if w == nil || (w.ResetsAt > 0 && now.Unix() >= w.ResetsAt) {
		return 0
	}
	return w.UsedPercent
}

// lastCodexSnapshot returns the newest snapshot of one log file.
func lastCodexSnapshot(path string, now time.Time) (Reading, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Reading{}, false
	}
	defer func() { _ = f.Close() }()
	var last codexLine
	found := false
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"used_percent"`)) {
			continue
		}
		var l codexLine
		if json.Unmarshal(line, &l) == nil && (l.Payload.RateLimits.Primary != nil || l.Payload.RateLimits.Secondary != nil) {
			last, found = l, true
		}
	}
	if !found {
		return Reading{}, false
	}
	rl := last.Payload.RateLimits
	return Reading{SessionPercent: rl.Primary.percentAt(now), WeeklyPercent: rl.Secondary.percentAt(now)}, true
}

// CommandSource runs an external command that prints one JSON object,
// {"session_percent": 12, "weekly_percent": 40}, so any account whose usage
// can be scripted can be capped.
type CommandSource struct {
	// Command is the executable and its arguments.
	Command []string
}

// Read implements Source.
func (s CommandSource) Read(ctx context.Context) (Reading, error) {
	if len(s.Command) == 0 {
		return Reading{}, errors.New("usage command is empty")
	}
	cmd := exec.CommandContext(ctx, s.Command[0], s.Command[1:]...)
	cmd.WaitDelay = pipeWait
	out, err := cmd.Output()
	// ErrWaitDelay: the command succeeded but left a process holding its pipe.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return Reading{}, fmt.Errorf("usage command failed: %w", err)
	}
	var v struct {
		Session float64 `json:"session_percent"`
		Weekly  float64 `json:"weekly_percent"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &v); err != nil {
		return Reading{}, fmt.Errorf("usage command output is not the expected JSON: %w", err)
	}
	return Reading{SessionPercent: v.Session, WeeklyPercent: v.Weekly}, nil
}
