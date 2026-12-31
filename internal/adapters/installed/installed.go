// Package installed finds out whether the binary of the running server was
// replaced by another version. A server keeps running the version it started
// with until its agent session ends.
package installed

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// versionTimeout bounds asking the installed binary for its version.
const versionTimeout = 5 * time.Second

// Binary watches the file a server was started from.
type Binary struct {
	path    string
	running string

	mu sync.Mutex
	// seen is the file version describes.
	seen    os.FileInfo
	version string
}

// New returns the binary at path, which is running with the given version.
func New(path, running string) *Binary {
	b := &Binary{path: path, running: running, version: running}
	b.seen, _ = os.Stat(path) // Without it the first check asks the binary.
	return b
}

// Replacement returns the version installed now when it is not the running
// one, else "". The binary is asked only after its file changed.
func (b *Binary) Replacement(ctx context.Context) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	info, err := os.Stat(b.path)
	if err != nil {
		return "" // Uninstalled, or an update is replacing it right now.
	}
	if b.seen == nil || info.Size() != b.seen.Size() || !info.ModTime().Equal(b.seen.ModTime()) {
		askCtx, cancel := context.WithTimeout(ctx, versionTimeout)
		version, err := Version(askCtx, b.path)
		cancel()
		if err != nil {
			return "" // Asked again next time.
		}
		b.seen, b.version = info, version
	}
	if b.version == b.running {
		return ""
	}
	return b.version
}

// Version asks a binary for its version: its version subcommand prints
// "aurora-dispatch <version>".
func Version(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.TrimPrefix(string(out), "aurora-dispatch ")), nil
}
