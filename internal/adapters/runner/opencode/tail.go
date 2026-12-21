package opencode

import (
	"strings"
	"sync"
	"unicode/utf8"
)

// tailBuffer keeps the tail of stderr for error reports.
type tailBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

// Write implements io.Writer, keeping only the last maxTailBytes.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	s := b.buf.String()
	if len(s) > maxTailBytes {
		s = s[len(s)-maxTailBytes:]
		b.buf.Reset()
		b.buf.WriteString(s)
	}
	return len(p), nil
}

// String returns the captured tail.
func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

const maxTailBytes = 8 * 1024

// truncate shortens s for logs and error details, never inside a character.
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "..."
}
