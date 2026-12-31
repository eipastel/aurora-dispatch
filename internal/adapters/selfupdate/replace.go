package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installed"
)

// versionTimeout bounds asking a binary for its version. It is generous: a
// virus scanner may read a new file first.
const versionTimeout = 30 * time.Second

// replace puts the new binary at target. It is started once before, so that a
// release that does not run here never replaces one that does.
func replace(ctx context.Context, target string, binary []byte, version string) error {
	removeOld(target)
	// The .exe suffix lets Windows start it.
	next, err := os.CreateTemp(filepath.Dir(target), "aurora-dispatch-*.new.exe")
	if err != nil {
		return fmt.Errorf("write the new version: %w", err)
	}
	defer func() { _ = os.Remove(next.Name()) }() // Gone already when it was installed.
	_, err = next.Write(binary)
	if err = errors.Join(err, next.Close(), os.Chmod(next.Name(), 0o755)); err != nil {
		return fmt.Errorf("write the new version: %w", err)
	}
	got, err := versionOf(ctx, next.Name())
	if err != nil {
		return fmt.Errorf("the new version does not start; nothing was installed: %w", err)
	}
	if got != version {
		return fmt.Errorf("the new version says it is %s, not %s; nothing was installed", got, version)
	}
	return swap(target, next.Name())
}

// swap renames next over target. Windows cannot overwrite a running binary,
// but it can rename it away, as install.ps1 does.
func swap(target, next string) error {
	if os.Rename(next, target) == nil {
		return nil
	}
	old := fmt.Sprintf("%s.%d.old", target, time.Now().UnixNano())
	if err := os.Rename(target, old); err != nil {
		return fmt.Errorf("move the old version away: %w", err)
	}
	if err := os.Rename(next, target); err != nil {
		return fmt.Errorf("install the new version: %w", errors.Join(err, os.Rename(old, target)))
	}
	removeOld(target)
	return nil
}

// removeOld deletes the copies earlier updates renamed away. The ones that
// still run cannot be deleted on Windows and stay for the next update.
func removeOld(target string) {
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, filepath.Base(target)+".") && strings.HasSuffix(name, ".old") {
			_ = os.Remove(filepath.Join(filepath.Dir(target), name))
		}
	}
}

// versionOf asks a binary for its version.
func versionOf(ctx context.Context, binary string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	return installed.Version(ctx, binary)
}
