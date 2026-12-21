package opencode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

const userConfig = `{"mine": true}`

// durable is a workspace with a user config and the state directory the
// server processes share.
type durable struct {
	ws, state, path string
}

func newDurable(t *testing.T) durable {
	t.Helper()
	d := durable{ws: t.TempDir(), state: t.TempDir()}
	d.path = filepath.Join(d.ws, "opencode.json")
	if err := os.WriteFile(d.path, []byte(userConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

// start takes a hold the way a task of a separate server process does.
func (d durable) start(t *testing.T) (*harness, string) {
	t.Helper()
	runDir := t.TempDir()
	h, err := newHarness(New(Config{StateDir: d.state}, nil), core.RunnerSpec{Workspace: d.ws, RunDir: runDir})
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	return h, runDir
}

// kill removes the run directory, as the sweep of a dead server does.
func kill(t *testing.T, runDir string) {
	t.Helper()
	if err := os.RemoveAll(runDir); err != nil {
		t.Fatal(err)
	}
}

func (d durable) sweep(t *testing.T) {
	t.Helper()
	if err := New(Config{StateDir: d.state}, nil).RestoreAbandoned(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (d durable) want(t *testing.T, when, content string) {
	t.Helper()
	data, err := os.ReadFile(d.path)
	if err != nil || !strings.Contains(string(data), content) {
		t.Fatalf("%s: config = %.60q (%v), want %q", when, data, err, content)
	}
}

// backups lists the workspace folders left in the state directory.
func (d durable) backups(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(d.state)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

func TestDurableConfigSurvivesAKilledProcess(t *testing.T) {
	d := newDurable(t)
	_, runDir := d.start(t)
	d.sweep(t)
	d.want(t, "task still running", "MANDATORY OVERRIDE")
	kill(t, runDir)
	d.sweep(t)
	d.want(t, "after the sweep", userConfig)
	if left := d.backups(t); len(left) != 0 {
		t.Errorf("backups left: %v", left)
	}
}

func TestDurableConfigSharedByProcesses(t *testing.T) {
	d := newDurable(t)
	a, _ := d.start(t)
	b, _ := d.start(t)
	a.restore()
	d.want(t, "second process still running", "MANDATORY OVERRIDE")
	b.restore()
	d.want(t, "last release", userConfig)
	if left := d.backups(t); len(left) != 0 {
		t.Errorf("backups left: %v", left)
	}
}

// A process that starts after a crash must not take the harness config the
// dead one left behind for the user's original.
func TestDurableConfigAfterACrashKeepsTheOriginal(t *testing.T) {
	d := newDurable(t)
	_, runDir := d.start(t)
	kill(t, runDir)
	h, _ := d.start(t)
	d.want(t, "running", "MANDATORY OVERRIDE")
	h.restore()
	d.want(t, "after release", userConfig)
}

func TestDurableConfigRemovesWhatDidNotExistAndRestoresDot(t *testing.T) {
	d := durable{ws: t.TempDir(), state: t.TempDir()}
	dot := filepath.Join(d.ws, ".opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(dot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dot, []byte(userConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	_, runDir := d.start(t)
	kill(t, runDir)
	d.sweep(t)
	if _, err := os.Stat(filepath.Join(d.ws, "opencode.json")); !os.IsNotExist(err) {
		t.Errorf("root config should be gone: %v", err)
	}
	if data, err := os.ReadFile(dot); err != nil || string(data) != userConfig {
		t.Errorf("dot config = %q (%v)", data, err)
	}
}

// A sweep may run long after the crash: a config edited since then wins, and
// the saved original is kept rather than destroyed.
func TestDurableSweepKeepsALaterEdit(t *testing.T) {
	d := newDurable(t)
	_, runDir := d.start(t)
	kill(t, runDir)
	if err := os.WriteFile(d.path, []byte(`{"edited": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d.sweep(t)
	d.want(t, "after the sweep", `{"edited": true}`)
	left := d.backups(t)
	if len(left) != 1 || !strings.Contains(left[0], ".kept-") {
		t.Errorf("the original should be kept aside: %v", left)
	}
}
