package task

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Checkpoint is a saved snapshot of task progress written by the worker while
// it runs.
type Checkpoint struct {
	// Plan describes the approach the worker is following.
	Plan string
	// Done lists finished steps.
	Done []string
	// FilesTouched lists workspace files the worker changed so far.
	FilesTouched []string
	// Remaining lists what is left to do.
	Remaining []string
	// Note carries anything the next worker must know.
	Note string
	// UpdatedAt is when the worker wrote the checkpoint.
	UpdatedAt time.Time
}

// checkpointFile is the JSON shape written to the run directory.
type checkpointFile struct {
	Plan         string   `json:"plan"`
	Done         []string `json:"done"`
	FilesTouched []string `json:"files_touched"`
	Remaining    []string `json:"remaining"`
	Note         string   `json:"note"`
	UpdatedAtRFC string   `json:"updated_at"`
}

// Marshal encodes the checkpoint as the JSON stored in the run directory.
func (c Checkpoint) Marshal() ([]byte, error) {
	file := checkpointFile{
		Plan:         c.Plan,
		Done:         c.Done,
		FilesTouched: c.FilesTouched,
		Remaining:    c.Remaining,
		Note:         c.Note,
		UpdatedAtRFC: c.UpdatedAt.UTC().Format(time.RFC3339),
	}
	data, err := json.Marshal(file)
	if err != nil {
		return nil, fmt.Errorf("%w: encode checkpoint: %v", ErrInternal, err)
	}
	return data, nil
}

// ParseCheckpoint decodes checkpoint JSON, tolerating partial files written
// while the worker was still writing.
func ParseCheckpoint(data []byte) (Checkpoint, error) {
	var file checkpointFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Checkpoint{}, fmt.Errorf("%w: parse checkpoint: %v", ErrInvalidArgument, err)
	}
	updatedAt := time.Time{}
	if file.UpdatedAtRFC != "" {
		parsed, err := time.Parse(time.RFC3339, file.UpdatedAtRFC)
		if err == nil {
			updatedAt = parsed
		}
	}
	return Checkpoint{
		Plan:         file.Plan,
		Done:         file.Done,
		FilesTouched: file.FilesTouched,
		Remaining:    file.Remaining,
		Note:         file.Note,
		UpdatedAt:    updatedAt,
	}, nil
}

// ProgressLine renders a short single-line progress text for listings.
func (c Checkpoint) ProgressLine() string {
	var b strings.Builder
	if c.Plan != "" {
		b.WriteString(c.Plan)
	}
	switch {
	case len(c.Done) > 0 && len(c.Remaining) > 0:
		fmt.Fprintf(&b, " (done %d, remaining %d)", len(c.Done), len(c.Remaining))
	case len(c.Done) > 0:
		fmt.Fprintf(&b, " (done %d)", len(c.Done))
	case len(c.Remaining) > 0:
		fmt.Fprintf(&b, " (remaining %d)", len(c.Remaining))
	}
	if c.Note != "" {
		if b.Len() > 0 {
			b.WriteString(" — ")
		}
		b.WriteString(c.Note)
	}
	if b.Len() == 0 {
		return ""
	}
	line := b.String()
	if len(line) > 300 {
		cut := 297
		for !utf8.RuneStart(line[cut]) {
			cut--
		}
		line = line[:cut] + "..."
	}
	return line
}
