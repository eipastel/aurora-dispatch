package task

import (
	"errors"
	"fmt"
	"strings"
)

// Error is an error carrying a stable code callers branch on.
type Error struct {
	// Code is one of the stable codes documented in docs/mcp-tools.md.
	Code string
	// Message is a human-readable explanation that never leaks secrets.
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Sentinels for every stable error code. Wrap them with %w to add context.
var (
	// ErrInvalidArgument reports a missing or malformed field.
	ErrInvalidArgument = &Error{Code: "invalid_argument", Message: "invalid argument"}
	// ErrInvalidWorkspace reports a workspace that does not exist, is not a
	// directory or is not absolute.
	ErrInvalidWorkspace = &Error{Code: "invalid_workspace", Message: "invalid workspace"}
	// ErrModelNotFound reports a forced model that is not configured.
	ErrModelNotFound = &Error{Code: "model_not_found", Message: "model not found"}
	// ErrModelUnavailable reports a forced model that cannot run now while
	// switching is not allowed.
	ErrModelUnavailable = &Error{Code: "model_unavailable", Message: "model unavailable"}
	// ErrTaskNotFound reports an unknown task id.
	ErrTaskNotFound = &Error{Code: "task_not_found", Message: "task not found"}
	// ErrTaskNotFinished reports a result request on a running task.
	ErrTaskNotFinished = &Error{Code: "task_not_finished", Message: "task not finished"}
	// ErrInvalidState reports an operation that does not fit the task state.
	ErrInvalidState = &Error{Code: "invalid_state", Message: "invalid state"}
	// ErrInternal reports an unexpected failure.
	ErrInternal = &Error{Code: "internal", Message: "internal error"}
	// ErrNoModelsConfigured reports that no model is configured, so no task
	// can be routed.
	ErrNoModelsConfigured = &Error{Code: "no_models_configured", Message: "no models configured; run aurora-dispatch models add"}
)

// CodeOf returns the stable code of err, or "internal" when err carries none.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ErrInternal.Code
}

// MessageOf returns the human-readable message of err without the code
// prefix, falling back to the full error text.
func MessageOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		msg := err.Error()
		prefix := e.Code + ": "
		return strings.TrimPrefix(msg, prefix)
	}
	return err.Error()
}
