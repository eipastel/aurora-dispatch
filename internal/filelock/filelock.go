// Package filelock makes server processes take turns through an operating
// system lock on a file. The lock is released when its process dies, so it
// never goes stale.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// poll is how often a busy lock is tried again.
const poll = 10 * time.Millisecond

// errBusy reports a lock another holder owns.
var errBusy = errors.New("lock is held")

// Acquire locks the file at path, creating it and its folder when missing,
// and waits while another holder has it. The file stays behind: removing it
// would let two processes lock different files of the same name.
func Acquire(ctx context.Context, path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		err := tryLock(f)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if errors.Is(err, errBusy) {
			select {
			case <-ticker.C:
				continue
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
}
