// Package selfupdate replaces the binary of aurora-dispatch with the latest
// published release.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/filelock"
)

// DefaultReleases is where the releases are published.
const DefaultReleases = "https://github.com/eipastel/aurora-dispatch/releases"

const (
	// checkInterval is the pause between checks, for all server processes
	// together. A check without a new release is one small request.
	checkInterval = 5 * time.Minute
	// updateTimeout bounds one check with its download.
	updateTimeout = 5 * time.Minute
	// lockWait is how long an automatic check waits for another process.
	lockWait = time.Second
)

// ErrNotARelease reports a binary that has no release version to compare,
// such as one built from source.
var ErrNotARelease = errors.New("this binary is not a published release")

// Config says what to update and from where.
type Config struct {
	// Executable is the binary to replace.
	Executable string
	// Version is the version of the running process.
	Version string
	// StateDir holds the lock and the time of the last check.
	StateDir string
	// Releases is the releases page, default DefaultReleases.
	Releases string
	// OS and Arch name the archive of this machine, as Go names them.
	OS, Arch string
}

// Updater installs newer releases.
type Updater struct {
	cfg    Config
	client *http.Client
	logger *slog.Logger
	now    func() time.Time
}

// New returns an updater.
func New(cfg Config, logger *slog.Logger) *Updater {
	if cfg.Releases == "" {
		cfg.Releases = DefaultReleases
	}
	return &Updater{cfg: cfg, client: &http.Client{}, logger: logger, now: time.Now}
}

// Auto updates when no server process has checked for a while. A binary that
// is not a release is left alone. It returns the installed version, or "".
func (u *Updater) Auto(ctx context.Context) (string, error) {
	if _, ok := parseVersion(u.cfg.Version); !ok || !u.due() {
		return "", nil
	}
	lockCtx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	unlock, err := filelock.Acquire(lockCtx, u.path("update.lock"))
	if errors.Is(err, context.DeadlineExceeded) {
		return "", nil // Another process is updating.
	}
	if err != nil {
		return "", err
	}
	defer unlock()
	if !u.due() { // The process that had the lock just checked.
		return "", nil
	}
	// Before the attempt, so that a failure is not repeated by every process.
	if err := os.WriteFile(u.path("update-check"), []byte(u.now().UTC().Format(time.RFC3339)), 0o600); err != nil {
		return "", fmt.Errorf("remember the update check: %w", err)
	}
	version, err := u.update(ctx)
	if err != nil {
		return "", fmt.Errorf("automatic update: %w", err)
	}
	if version != "" {
		u.logger.Info("installed a new version; new sessions use it", "version", version, "running", u.cfg.Version)
	}
	return version, nil
}

// Now updates at once. It returns the installed version, or "" when the
// installed one is already the latest.
func (u *Updater) Now(ctx context.Context) (string, error) {
	if _, ok := parseVersion(u.cfg.Version); !ok {
		return "", fmt.Errorf("%w (version %s)", ErrNotARelease, u.cfg.Version)
	}
	unlock, err := filelock.Acquire(ctx, u.path("update.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	return u.update(ctx)
}

// path is a file of the updater in the state directory.
func (u *Updater) path(name string) string { return filepath.Join(u.cfg.StateDir, name) }

// due reports whether the last check is old enough.
func (u *Updater) due() bool {
	content, err := os.ReadFile(u.path("update-check"))
	if err != nil {
		return true
	}
	last, err := time.Parse(time.RFC3339, string(content))
	since := u.now().Sub(last)
	return err != nil || since >= checkInterval || since < 0
}

// update installs the latest release when it is newer than the installed
// binary, which may already be newer than this process.
func (u *Updater) update(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	target, err := filepath.EvalSymlinks(u.cfg.Executable)
	if err != nil {
		return "", fmt.Errorf("find the installed binary: %w", err)
	}
	latest, err := u.latest(ctx)
	if err != nil {
		return "", err
	}
	current, err := versionOf(ctx, target)
	if err != nil {
		return "", fmt.Errorf("ask the installed binary for its version: %w", err)
	}
	if !newer(latest, current) {
		return "", nil
	}
	binary, err := u.download(ctx, latest)
	if err != nil {
		return "", err
	}
	if err := replace(ctx, target, binary, latest); err != nil {
		return "", err
	}
	return latest, nil
}
