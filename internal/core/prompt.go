package core

import (
	"fmt"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// BuildPrompt renders the full worker prompt for one execution: the task
// instructions, the output expectations and the working rules, optionally
// preceded by a handoff brief.
func BuildPrompt(t task.Task, brief string, checkpointPath string) string {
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
		fmt.Fprintf(&b, "- Write the requested output to exactly these paths inside the workspace: %s.\n",
			strings.Join(t.Deliverables, ", "))
	}
	b.WriteString("- Work only inside the workspace you were given. Never create files outside it.\n")
	b.WriteString("- Create only the files listed in the deliverables above. Never create summary, report, README, log, cache or note files: the supervisor receives your summary as data, never as a file. If the task lists no deliverables, create no files at all.\n")
	b.WriteString("- Do not initialize git repositories and do not leave temporary files behind.\n")
	if len(t.ProtectedPaths) > 0 {
		fmt.Fprintf(&b, "- These paths are PROTECTED. Do not modify, move or delete them (reading them is fine): %s.\n",
			strings.Join(t.ProtectedPaths, ", "))
	}
	fmt.Fprintf(&b, "\nCHECKPOINT FILE: %s\n", PortablePath(checkpointPath))
	fmt.Fprintf(&b, "Keep the JSON checkpoint at exactly this absolute path, updated after every finished step.\n")
	b.WriteString("\nFINAL MESSAGE\n")
	b.WriteString("- When you finish, your final message must be a short summary of what you did and anything the supervisor must know. It is delivered as the task result. End it with a last line that is exactly AURORA-STATUS: DONE when every requirement is met, or AURORA-STATUS: INCOMPLETE - <short reason> when anything is missing.\n")
	return b.String()
}
