// Package configbackup replaces files of a workspace while tasks run in it
// and keeps the user's originals on disk, outside the workspace, so neither a
// killed process nor a second server process can lose them. See
// docs/adr/0021-durable-harness-config-backup.md.
package configbackup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/filelock"
)

// keptMark names a folder set aside because the workspace was edited.
const keptMark = ".kept-"

// keptName is a new folder name for what is set aside from a backup.
func keptName(dir string) string {
	return fmt.Sprintf("%s%s%d", dir, keptMark, time.Now().UnixNano())
}

// Store holds the backups of every workspace below one state directory,
// which every process using the same workspaces must share.
type Store struct {
	dir    string
	logger *slog.Logger
}

// New returns a store rooted at dir.
func New(dir string, logger *slog.Logger) *Store {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Store{dir: dir, logger: logger}
}

// Hold is one task's claim on the replaced files of a workspace.
type Hold struct {
	store  *Store
	dir    string
	path   string
	runDir string
}

// Acquire replaces the files for one task, saving the originals first unless
// another task already did. The hold lasts while runDir exists.
func (s *Store) Acquire(ctx context.Context, workspace, runDir string, files []File) (*Hold, error) {
	workspace, err := filepath.Abs(workspace)
	if err != nil {
		return nil, fmt.Errorf("configbackup: workspace path: %w", err)
	}
	// One folder must have one key, however its path was spelled.
	if resolved, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = resolved
	}
	unlock, err := filelock.Acquire(ctx, s.lockFile())
	if err != nil {
		return nil, err
	}
	defer unlock()
	sum := sha256.Sum256([]byte(workspace))
	dir := filepath.Join(s.dir, hex.EncodeToString(sum[:12]))
	m, err := s.current(dir, runDir)
	if err != nil {
		return nil, err
	}
	if m == nil {
		if m, err = create(dir, workspace, files); err != nil {
			return nil, err
		}
	}
	h := &Hold{store: s, dir: dir, runDir: runDir}
	if h.path, err = addHolder(dir, runDir); err == nil {
		err = m.install()
	}
	if err != nil {
		_, releaseErr := h.release()
		return nil, errors.Join(err, releaseErr)
	}
	return h, nil
}

// current returns the backup still in use by live holders, or nil when the
// workspace is free, restoring first what dead holders left behind.
func (s *Store) current(dir, runDir string) (*manifest, error) {
	m, err := load(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, os.RemoveAll(dir)
	}
	if err != nil {
		return nil, err
	}
	live, err := prune(dir, runDir)
	if err != nil || live > 0 {
		return m, err
	}
	return nil, s.abandon(dir, m)
}

// lockFile guards every change to the backups, across processes.
func (s *Store) lockFile() string { return filepath.Join(s.dir, "lock") }

// Release drops the hold; the last one restores the originals. When a
// replaced file was edited meanwhile, the edited version is saved and the
// folder that holds it is returned.
func (h *Hold) Release(ctx context.Context) (saved string, err error) {
	unlock, err := filelock.Acquire(ctx, h.store.lockFile())
	if err != nil {
		return "", err
	}
	defer unlock()
	return h.release()
}

// release is Release under the lock.
func (h *Hold) release() (saved string, err error) {
	if h.path != "" {
		if err := os.Remove(h.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("configbackup: drop holder: %w", err)
		}
	}
	m, err := load(h.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if live, err := prune(h.dir, h.runDir); err != nil || live > 0 {
		return "", err
	}
	if saved, err = m.saveEdited(keptName(h.dir)); err != nil {
		return "", err
	}
	if _, err := m.restore(false); err != nil {
		return saved, err
	}
	return saved, os.RemoveAll(h.dir)
}

// RestoreAbandoned restores every workspace whose holders are all dead.
func (s *Store) RestoreAbandoned(ctx context.Context) error {
	unlock, err := filelock.Acquire(ctx, s.lockFile())
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("configbackup: list backups: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || strings.Contains(e.Name(), keptMark) {
			continue
		}
		_, err := s.current(filepath.Join(s.dir, e.Name()), "")
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// abandon restores a backup whose holders died. It may run long after they
// did, so a file edited since then is left alone and the backup set aside.
func (s *Store) abandon(dir string, m *manifest) error {
	if _, err := os.Stat(m.Workspace); err != nil {
		// Possibly an unmounted drive: keep the backup for a later try.
		s.logger.Warn("workspace unavailable; config backup kept", "workspace", m.Workspace, "error", err)
		return nil
	}
	edited, err := m.restore(true)
	if err != nil {
		return err
	}
	if !edited {
		return os.RemoveAll(dir)
	}
	kept := keptName(dir)
	s.logger.Warn("workspace config edited since the run; original kept aside", "workspace", m.Workspace, "backup", kept)
	return os.Rename(dir, kept)
}
