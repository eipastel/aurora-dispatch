package core

import "strings"

// Workers end their final message with a status line, so a worker that gave
// up is not recorded as a success. The marker is structural, never a guess
// from the wording of the summary, which depends on the language.
const (
	statusDone       = "AURORA-STATUS: DONE"
	statusIncomplete = "AURORA-STATUS: INCOMPLETE"
	statusBlocked    = "AURORA-STATUS: BLOCKED"
)

// verdict is what the worker said about its own work.
type verdict int

// The verdicts. A message without a marker counts as done, so harnesses and
// older workers keep working.
const (
	verdictDone verdict = iota
	// verdictIncomplete means useful work was delivered, but not all of it.
	verdictIncomplete
	// verdictBlocked means nothing useful was delivered.
	verdictBlocked
)

// splitStatus removes the status line from a final message and returns the
// worker's verdict with its reason.
func splitStatus(summary string) (clean string, v verdict, reason string) {
	lines := strings.Split(strings.TrimRight(summary, " \n\r\t"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	clean = strings.TrimSpace(strings.Join(lines[:len(lines)-1], "\n"))
	if strings.EqualFold(last, statusDone) {
		return clean, verdictDone, ""
	}
	for marker, v := range map[string]verdict{statusIncomplete: verdictIncomplete, statusBlocked: verdictBlocked} {
		if strings.HasPrefix(strings.ToUpper(last), marker) {
			return clean, v, strings.TrimSpace(strings.TrimLeft(last[len(marker):], " :-—"))
		}
	}
	return summary, verdictDone, ""
}
