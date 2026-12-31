package task

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Request is the submit input: what the supervisor asks for.
type Request struct {
	// Instructions describes what the task must do.
	Instructions string
	// Workspace is the absolute path of an existing directory.
	Workspace string
	// Outputs lists requested output kinds as raw strings.
	Outputs []string
	// Role is the raw working method; empty derives it from Outputs.
	Role string
	// Testing is the raw testing level; empty means focused.
	Testing string
	// DifficultyHint is an optional hint, not an order.
	DifficultyHint string
	// Model optionally forces a model, <provider>/<model>.
	Model string
	// AllowModelSwitch overrides the default handoff rule when set.
	AllowModelSwitch *bool
	// ProtectedPaths lists globs relative to the workspace that must not be
	// modified.
	ProtectedPaths []string
	// Deliverables lists paths relative to the workspace for the output.
	Deliverables []string
	// Title is a short label for listings.
	Title string
	// TimeLimit caps each worker run; zero means the configured default.
	TimeLimit time.Duration
}

// MaxTimeLimit is the longest time limit a task may ask for.
const MaxTimeLimit = 24 * time.Hour

// Validate checks the request fields, without touching the filesystem.
func (r Request) Validate() error {
	if strings.TrimSpace(r.Instructions) == "" {
		return fmt.Errorf("%w: instructions is required", ErrInvalidArgument)
	}
	if r.Workspace == "" {
		return fmt.Errorf("%w: workspace is required", ErrInvalidArgument)
	}
	if !filepath.IsAbs(r.Workspace) {
		return fmt.Errorf("%w: workspace must be an absolute path", ErrInvalidWorkspace)
	}
	if filepath.Clean(r.Workspace) != r.Workspace {
		return fmt.Errorf("%w: workspace must be a clean absolute path", ErrInvalidWorkspace)
	}
	if r.TimeLimit < 0 || r.TimeLimit > MaxTimeLimit {
		return fmt.Errorf("%w: the time limit must be between 1 second and %s", ErrInvalidArgument, MaxTimeLimit)
	}
	if r.DifficultyHint != "" {
		if _, err := ParseDifficulty(r.DifficultyHint); err != nil {
			return err
		}
	}
	if _, err := ParseOutputKinds(r.Outputs); err != nil {
		return err
	}
	if _, err := ParseRole(r.Role); err != nil {
		return err
	}
	testing, err := ParseTesting(r.Testing)
	if err != nil {
		return err
	}
	if Role(r.Role) == RoleTester && testing == TestingNone {
		return fmt.Errorf("%w: a tester with testing none may run nothing; use testing focused or full, "+
			"or role coder to only write tests", ErrInvalidArgument)
	}
	for _, glob := range r.ProtectedPaths {
		if strings.TrimSpace(glob) == "" {
			return fmt.Errorf("%w: protected path is empty", ErrInvalidArgument)
		}
	}
	for _, d := range r.Deliverables {
		if err := validateRelPath(d); err != nil {
			return err
		}
	}
	return nil
}

// validateRelPath rejects absolute paths and escapes above the workspace.
func validateRelPath(p string) error {
	if strings.TrimSpace(p) == "" {
		return fmt.Errorf("%w: deliverable path is empty", ErrInvalidArgument)
	}
	if filepath.IsAbs(p) {
		return fmt.Errorf("%w: deliverable %q must be relative to the workspace", ErrInvalidArgument, p)
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if strings.HasPrefix(clean, "../") || clean == ".." {
		return fmt.Errorf("%w: deliverable %q escapes the workspace", ErrInvalidArgument, p)
	}
	return nil
}
