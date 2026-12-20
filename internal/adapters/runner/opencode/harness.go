package opencode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// harness is one task's hold on the per-run opencode configuration installed
// inside a workspace. The agent system prompt replaces the harness defaults.
//
// Verified against opencode v2.6.4 (docs/adr/0002-opencode-integration.md):
// only a direct opencode.json in the working directory applies a custom
// agent's system prompt; .opencode configs and the OPENCODE_CONFIG* env
// variables register the agent but drop its system prompt. The configuration
// therefore lives at the workspace root while a task runs.
//
// Tasks may run in parallel in the same workspace, so the installation is
// shared and reference counted: the first task installs it and remembers the
// original files, the last task to finish puts everything back.
type harness struct {
	installs  *workspaceInstalls
	workspace string
}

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
	key := filepath.Clean(spec.Workspace)
	w := r.installs
	w.mu.Lock()
	defer w.mu.Unlock()
	if in, ok := w.by[key]; ok {
		in.refs++
		return &harness{installs: w, workspace: key}, nil
	}
	content, err := r.configJSON()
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
// puts every original file back.
func (h *harness) restore() {
	w := h.installs
	w.mu.Lock()
	defer w.mu.Unlock()
	in, ok := w.by[h.workspace]
	if !ok {
		return
	}
	in.refs--
	if in.refs > 0 {
		return
	}
	in.undo()
	delete(w.by, h.workspace)
}

// Output truncation thresholds (opencode defaults are 2000 lines and 50 KB).
const (
	toolOutputMaxLines = 400
	toolOutputMaxBytes = 20480
)

// configJSON renders the per-run opencode configuration.
func (r *Runner) configJSON() ([]byte, error) {
	cfg := map[string]any{
		"$schema":       "https://opencode.ai/config.json",
		"default_agent": r.agent,
		"update":        "disable",
		"share":         "disabled",
		"snapshots":     false,
		// Long tool outputs are resent on every step; cap them hard.
		"tool_output": map[string]any{"max_lines": toolOutputMaxLines, "max_bytes": toolOutputMaxBytes},
		"agents": map[string]any{
			r.agent: map[string]any{
				"description": "aurora-dispatch delegated task executor",
				"mode":        "primary",
				"steps":       r.maxSteps,
				"system":      SystemPrompt,
			},
		},
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("opencode: encode config: %w", err)
	}
	return data, nil
}
