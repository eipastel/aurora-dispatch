package task

import "fmt"

// Testing says how much the worker checks its own work.
type Testing string

// The testing levels a task can ask for.
const (
	// TestingNone runs nothing: somebody else checks the work.
	TestingNone Testing = "none"
	// TestingBuild only compiles, type-checks or lints.
	TestingBuild Testing = "build"
	// TestingFocused runs the checks that cover the change. It is the default.
	TestingFocused Testing = "focused"
	// TestingFull runs every check of the project.
	TestingFull Testing = "full"
)

// ParseTesting converts a raw string into a testing level; empty means
// TestingFocused.
func ParseTesting(raw string) (Testing, error) {
	switch level := Testing(raw); level {
	case "":
		return TestingFocused, nil
	case TestingNone, TestingBuild, TestingFocused, TestingFull:
		return level, nil
	}
	return "", fmt.Errorf("%w: testing must be none, build, focused or full, not %q", ErrInvalidArgument, raw)
}
