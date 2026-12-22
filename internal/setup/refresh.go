package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// Refresh applies the configuration file again when another session changed
// it (ADR-0026). An unreadable, invalid or missing file keeps the
// configuration in use.
func (s *Service) Refresh() error {
	// A change in progress applies the newest file itself, and it may take
	// long: nobody waits for it.
	if !s.changing.TryLock() {
		return nil
	}
	defer s.changing.Unlock()
	if _, err := os.Stat(s.deps.ConfigPath); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	cfg, err := platform.Load(s.deps.ConfigPath)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		return fmt.Errorf("the changed configuration is not applied: %w", err)
	}
	if s.inUse(cfg) {
		return nil
	}
	s.Apply(cfg)
	s.deps.Logger.Info("configuration changed by another session applied", "models", len(cfg.Models))
	return nil
}

// inUse reports whether cfg holds what the server already applied. Applying
// it anyway would forget which keys rest and the usage read so far.
func (s *Service) inUse(cfg platform.File) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return same(cfg.Models, s.applied.Models) && sameMap(cfg.Credentials, s.applied.Credentials) &&
		sameMap(cfg.Accounts, s.applied.Accounts) && sameMap(cfg.Plans, s.applied.Plans)
}

// same compares two lists; none and an empty one are equal.
func same[T any](a, b []T) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}

// sameMap compares two maps; none and an empty one are equal.
func sameMap[T any](a, b map[string]T) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}
