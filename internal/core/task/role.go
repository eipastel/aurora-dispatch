package task

import "fmt"

// Role says which working method the worker follows.
type Role string

// The roles a task can ask for.
const (
	// RoleCoder writes or changes code.
	RoleCoder Role = "coder"
	// RoleReviewer finds problems and changes nothing.
	RoleReviewer Role = "reviewer"
	// RoleTester writes and runs tests.
	RoleTester Role = "tester"
	// RoleWriter writes documentation.
	RoleWriter Role = "writer"
)

// ParseRole converts a raw string into a role. Empty stays empty: the role is
// then taken from the requested outputs.
func ParseRole(raw string) (Role, error) {
	switch r := Role(raw); r {
	case "", RoleCoder, RoleReviewer, RoleTester, RoleWriter:
		return r, nil
	}
	return "", fmt.Errorf("%w: role must be coder, reviewer, tester or writer, not %q", ErrInvalidArgument, raw)
}

// EffectiveRole returns the role the supervisor set or, without one, the role
// the outputs imply. It is empty when neither says anything.
func (t Task) EffectiveRole() Role {
	if t.Role != "" {
		return t.Role
	}
	asked := make(map[OutputKind]bool, len(t.Outputs))
	for _, k := range t.Outputs {
		asked[k] = true
	}
	switch {
	case asked[OutputCode]:
		return RoleCoder
	case asked[OutputDocs]:
		return RoleWriter
	case asked[OutputReview]:
		return RoleReviewer
	}
	return ""
}
