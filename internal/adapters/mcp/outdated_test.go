package mcp

import (
	"context"
	"strings"
	"testing"
)

// installedVersion is a fixed answer to what is installed.
type installedVersion string

func (v installedVersion) Replacement(context.Context) string { return string(v) }

func TestUpdateNoticeSaysWhatToRestart(t *testing.T) {
	for name, tc := range map[string]struct {
		opts []Option
		want string
	}{
		"one server per session": {nil, "open a new session"},
		"shared server":          {[]Option{WithSharedProcess()}, "restart it once the tasks of every session are finished"},
	} {
		engine, _ := newTestEngine(t)
		s := New(engine, testLogger(), append(tc.opts, WithVersion("1.0.0"), WithInstalledVersion(installedVersion("1.0.1")))...)
		if notice := s.updateNotice(t.Context()); !strings.Contains(notice, tc.want) {
			t.Errorf("%s: notice = %q, want %q", name, notice, tc.want)
		}
	}
}
