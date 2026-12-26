package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/configbackup"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

// harness is one task's hold on the per-run opencode configuration installed
// inside a workspace. It adds the worker rules to opencode's own prompt.
//
// Verified against opencode v2.6.4: an agent without a "system" field keeps the
// default prompt, and the files under "instructions" are added to it, also from
// outside the workspace (ADR-0030). The configuration lives at the workspace
// root because opencode ignores parts of it elsewhere (ADR-0002).
//
// Tasks may run in parallel in the same workspace, so the installation is
// shared and reference counted: the first task installs it and remembers the
// original files, the last task to finish puts everything back. With a state
// directory the originals are kept on disk and the count spans processes.
type harness struct {
	installs  *workspaceInstalls
	workspace string
	// hold is set instead of installs when the backup is durable.
	hold   *configbackup.Hold
	logger *slog.Logger
}

// backupWait bounds the wait for another process using the backups.
const backupWait = 30 * time.Second

// workspaceInstalls tracks the shared installation per workspace.
type workspaceInstalls struct {
	mu sync.Mutex
	by map[string]*install
}

func newWorkspaceInstalls() *workspaceInstalls {
	return &workspaceInstalls{by: make(map[string]*install)}
}

// install holds what was in the workspace before the configuration went in.
type install struct {
	refs        int
	path        string
	original    []byte
	hadOriginal bool
	dotPath     string
	dotOriginal []byte
	hadDot      bool
}

// newHarness takes a hold on the workspace configuration, installing it when
// no other task already did.
func newHarness(r *Runner, spec core.RunnerSpec) (*harness, error) {
	if r.backups != nil {
		return newDurableHarness(r, spec)
	}
	key := filepath.Clean(spec.Workspace)
	w := r.installs
	w.mu.Lock()
	defer w.mu.Unlock()
	if in, ok := w.by[key]; ok {
		in.refs++
		return &harness{installs: w, workspace: key}, nil
	}
	content, err := r.configJSON(spec)
	if err != nil {
		return nil, err
	}
	in, err := setupInstall(key, content)
	if err != nil {
		return nil, err
	}
	in.refs = 1
	w.by[key] = in
	return &harness{installs: w, workspace: key}, nil
}

// newDurableHarness installs the configuration through the on-disk backup.
func newDurableHarness(r *Runner, spec core.RunnerSpec) (*harness, error) {
	content, err := r.configJSON(spec)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), backupWait)
	defer cancel()
	hold, err := r.backups.Acquire(ctx, spec.Workspace, spec.RunDir, []configbackup.File{
		{Path: "opencode.json", Content: content},
		// A .opencode config would override ours.
		{Path: ".opencode/opencode.json"},
	})
	if err != nil {
		return nil, fmt.Errorf("opencode: install config: %w", err)
	}
	return &harness{hold: hold, logger: r.logger}, nil
}

// setupInstall writes the configuration into the workspace, keeping the originals in
// memory. A .opencode config would override ours, so it is parked too.
func setupInstall(workspace string, content []byte) (*install, error) {
	in := &install{
		path:    filepath.Join(workspace, "opencode.json"),
		dotPath: filepath.Join(workspace, ".opencode", "opencode.json"),
	}
	if data, err := os.ReadFile(in.path); err == nil {
		in.original, in.hadOriginal = data, true
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("opencode: read existing config: %w", err)
	}
	if data, err := os.ReadFile(in.dotPath); err == nil {
		in.dotOriginal, in.hadDot = data, true
		if err := os.Remove(in.dotPath); err != nil {
			return nil, fmt.Errorf("opencode: move .opencode config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("opencode: read .opencode config: %w", err)
	}
	if err := os.WriteFile(in.path, content, 0o644); err != nil {
		in.undo()
		return nil, fmt.Errorf("opencode: write config: %w", err)
	}
	return in, nil
}

// undo puts the workspace back exactly as it was found.
func (in *install) undo() {
	if in.hadOriginal {
		_ = os.WriteFile(in.path, in.original, 0o644)
	} else {
		_ = os.Remove(in.path)
	}
	if in.hadDot {
		_ = os.WriteFile(in.dotPath, in.dotOriginal, 0o644)
	}
}

// restore releases the hold; the last release removes the configuration and
// puts every original file back. It returns a note for the task's summary
// when that replaced an edited file.
func (h *harness) restore() (note string) {
	if h.hold != nil {
		// The task may be cancelled already; the files still go back.
		ctx, cancel := context.WithTimeout(context.Background(), backupWait)
		defer cancel()
		saved, err := h.hold.Release(ctx)
		if err != nil {
			h.logger.Error("restore workspace config; backup kept", "error", err)
		}
		if saved == "" {
			return ""
		}
		h.logger.Warn("workspace config edited during the run; edited version saved", "saved", saved)
		return "Note: the workspace's opencode configuration was edited while the task ran. " +
			"aurora-dispatch replaces that file during a run, so the original was put back and the edited version saved in " + saved + "."
	}
	w := h.installs
	w.mu.Lock()
	defer w.mu.Unlock()
	in, ok := w.by[h.workspace]
	if !ok {
		return ""
	}
	in.refs--
	if in.refs > 0 {
		return ""
	}
	in.undo()
	delete(w.by, h.workspace)
	return ""
}

// Output truncation thresholds (opencode defaults are 2000 lines and 50 KB).
const (
	toolOutputMaxLines = 400
	toolOutputMaxBytes = 20480
)

// configJSON renders the per-run opencode configuration.
func (r *Runner) configJSON(spec core.RunnerSpec) ([]byte, error) {
	rules, err := r.rulesFile(spec)
	if err != nil {
		return nil, err
	}
	cfg := map[string]any{
		"$schema":       "https://opencode.ai/config.json",
		"default_agent": r.agent,
		"update":        "disable",
		"share":         "disabled",
		"snapshots":     false,
		"instructions":  []string{filepath.ToSlash(rules)},
		// Long tool outputs are resent on every step; cap them hard.
		"tool_output": map[string]any{"max_lines": toolOutputMaxLines, "max_bytes": toolOutputMaxBytes},
		"agents": map[string]any{
			r.agent: map[string]any{
				"description": "aurora-dispatch delegated task executor",
				"mode":        "primary",
				"steps":       r.maxSteps,
			},
		},
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("opencode: encode config: %w", err)
	}
	return data, nil
}
