package task

import "fmt"

// OutputKind says what a task must produce.
type OutputKind string

// The output kinds a task can request.
const (
	// OutputCode asks for source code changes.
	OutputCode OutputKind = "code"
	// OutputDocs asks for documentation.
	OutputDocs OutputKind = "docs"
	// OutputExplanation asks for an explanation.
	OutputExplanation OutputKind = "explanation"
	// OutputAnalysis asks for an analysis.
	OutputAnalysis OutputKind = "analysis"
	// OutputReview asks for a review.
	OutputReview OutputKind = "review"
	// OutputResearch asks for research findings.
	OutputResearch OutputKind = "research"
)

// outputKinds lists every valid output kind.
var outputKinds = map[OutputKind]bool{
	OutputCode:        true,
	OutputDocs:        true,
	OutputExplanation: true,
	OutputAnalysis:    true,
	OutputReview:      true,
	OutputResearch:    true,
}

// Valid reports whether k is a known output kind.
func (k OutputKind) Valid() bool { return outputKinds[k] }

// ParseOutputKinds converts raw strings into output kinds, rejecting unknown
// values. An empty input yields an empty slice.
func ParseOutputKinds(raw []string) ([]OutputKind, error) {
	kinds := make([]OutputKind, 0, len(raw))
	seen := make(map[OutputKind]bool, len(raw))
	for _, r := range raw {
		k := OutputKind(r)
		if !k.Valid() {
			return nil, fmt.Errorf("%w: unknown output kind %q", ErrInvalidArgument, r)
		}
		if !seen[k] {
			seen[k] = true
			kinds = append(kinds, k)
		}
	}
	return kinds, nil
}
