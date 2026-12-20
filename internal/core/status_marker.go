package core

import "strings"

// Workers end their final message with a status line, so a worker that gave
// up is not recorded as a success. The marker is structural, never a guess
// from the wording of the summary, which depends on the language.
const (
	statusDone       = "AURORA-STATUS: DONE"
	statusIncomplete = "AURORA-STATUS: INCOMPLETE"
)

// splitStatus removes the status line from a final message. It reports
// whether the worker declared the task incomplete and why. A message without
// a marker counts as done, so harnesses and older workers keep working.
func splitStatus(summary string) (clean string, incomplete bool, reason string) {
	lines := strings.Split(strings.TrimRight(summary, " \n\r\t"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "":
			continue
		case strings.EqualFold(line, statusDone):
			return strings.TrimSpace(strings.Join(lines[:i], "\n")), false, ""
		case strings.HasPrefix(strings.ToUpper(line), statusIncomplete):
			reason = strings.TrimSpace(strings.TrimLeft(line[len(statusIncomplete):], " :-—"))
			return strings.TrimSpace(strings.Join(lines[:i], "\n")), true, reason
		}
		break
	}
	return summary, false, ""
}
