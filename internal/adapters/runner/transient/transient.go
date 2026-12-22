// Package transient tells the failures of a provider or of the connection
// apart from the failures of a task, for the runners (ADR-0028).
package transient

import (
	"regexp"
	"strings"
)

// connectionCodes are whole words: "FileNotFoundError" contains "enotfound".
var connectionCodes = regexp.MustCompile(`\b(econnreset|etimedout|econnrefused|enotfound|eai_again|epipe)\b`)

// signs are the texts of a passing provider or connection problem.
var signs = []string{
	"socket connection was closed", "socket hang up", "connection reset", "connection error",
	"fetch failed", "network error", "bad gateway", "service unavailable", "gateway timeout",
	"internal server error", "provider blocked the response",
}

// Is reports whether an error is worth another attempt, from its HTTP status
// (0 when unknown) and its text. A client error status other than 408 means
// the request itself is wrong, whatever the text says.
func Is(status int, text string) bool {
	switch {
	case status == 408, status >= 500 && status <= 504 && status != 501, status >= 520 && status <= 529:
		return true
	case status >= 400 && status < 500:
		return false
	}
	lower := strings.ToLower(text)
	for _, sign := range signs {
		if strings.Contains(lower, sign) {
			return true
		}
	}
	return connectionCodes.MatchString(lower)
}
