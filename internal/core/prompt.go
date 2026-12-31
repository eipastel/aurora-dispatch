package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// BuildPrompt renders the full worker prompt for one execution: the task
// instructions, the output expectations, what the project documents, the role,
// how much to test and the time limit, optionally preceded by a handoff brief.
// The rules every task shares are in WorkerInstructions.
func BuildPrompt(t task.Task, guide ProjectGuide, brief, checkpointPath string, limit time.Duration) string {
	var b strings.Builder
	if brief != "" {
		b.WriteString(brief)
		b.WriteString("\n\n")
	}
	b.WriteString("TASK\n")
	if t.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", t.Title)
	}
	b.WriteString("\n")
	b.WriteString(strings.TrimSpace(t.Instructions))
	b.WriteString("\n\nREQUIREMENTS\n")
	if len(t.Outputs) > 0 {
		kinds := make([]string, 0, len(t.Outputs))
		for _, k := range t.Outputs {
			kinds = append(kinds, string(k))
		}
		fmt.Fprintf(&b, "- Produce this kind of output: %s.\n", strings.Join(kinds, ", "))
	}
	if len(t.Deliverables) > 0 {
		fmt.Fprintf(&b, "- Write the requested output to these exact paths inside the workspace: %s.\n",
			strings.Join(t.Deliverables, ", "))
	}
	b.WriteString("- Work only inside the workspace, and leave in it only what the task needs. Your report is the final message, never a file.\n")
	if len(t.ProtectedPaths) > 0 {
		fmt.Fprintf(&b, "- These paths are PROTECTED. Do not modify, move or delete them (reading them is fine): %s.\n",
			strings.Join(t.ProtectedPaths, ", "))
	}
	if section := guide.section(); section != "" {
		b.WriteString("\n" + section)
	}
	if section, ok := roleSections[t.EffectiveRole()]; ok {
		b.WriteString("\n" + section + "\n")
	}
	testing := t.Testing
	if testing == "" { // A task stored by an older version.
		testing = task.TestingFocused
	}
	b.WriteString("\n" + testingSections[testing] + "\n")
	fmt.Fprintf(&b, "\nTIME LIMIT: this run is stopped after %s. Finish and report before that; if the work will not fit, keep it in a usable state and the checkpoint current.\n", limit)
	fmt.Fprintf(&b, "\nCHECKPOINT FILE: %s\n", PortablePath(checkpointPath))
	fmt.Fprintf(&b, "Keep the JSON checkpoint at exactly this absolute path, updated after every major milestone.\n")
	b.WriteString("\nFINAL MESSAGE\n")
	b.WriteString("- End with a short summary of what you did, what you checked and what the supervisor must know. Its last line is exactly AURORA-STATUS: DONE, AURORA-STATUS: INCOMPLETE - <what is missing> or AURORA-STATUS: BLOCKED - <reason>.\n")
	return b.String()
}
