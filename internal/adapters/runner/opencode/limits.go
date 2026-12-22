package opencode

import (
	"regexp"
	"strings"
)

// overloadCode is the code one provider sends, without a status, when it is
// overloaded. It must stand alone: any number may contain these digits.
var overloadCode = regexp.MustCompile(`\b1305\b`)

// requestSigns name a request the model can never take, however long the task
// waits. Such errors often mention a limit too.
var requestSigns = []string{
	"context length", "context window", "context_length", "context limit", "maximum context",
	"prompt is too long", "input is too long", "max_tokens", "maximum output", "maximum tokens",
}

// isLimitSignal reports whether an error names quota exhaustion.
func isLimitSignal(errType string, status int, message string) bool {
	if status == 429 || strings.Contains(errType, "rate-limit") {
		return true
	}
	needle := strings.ToLower(strings.Join([]string{errType, message}, " "))
	for _, sign := range requestSigns {
		if strings.Contains(needle, sign) {
			return false
		}
	}
	for _, sign := range []string{
		"rate-limit", "rate limit", "ratelimit", "quota", "usage limit",
		"limit reached", "limit exceeded", "too many requests", "overloaded",
		"temporarily overloaded", "free-limit", "free usage",
	} {
		if strings.Contains(needle, sign) {
			return true
		}
	}
	return overloadCode.MatchString(needle)
}

// isAccountLimit reports whether a limit error belongs to a whole
// subscription account (for example a ChatGPT plan) instead of one model.
func isAccountLimit(errType, message string) bool {
	needle := strings.ToLower(errType + " " + message)
	for _, sign := range []string{"chatgpt-limit", "subscription_sharing", "subscription sharing", "chatgpt usage limit"} {
		if strings.Contains(needle, sign) {
			return true
		}
	}
	return false
}
