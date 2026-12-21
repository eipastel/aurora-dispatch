package opencode

import "strings"

// isLimitSignal reports whether an error names quota exhaustion.
func isLimitSignal(errType string, status int, message string) bool {
	if status == 429 {
		return true
	}
	needle := strings.ToLower(strings.Join([]string{errType, message}, " "))
	for _, sign := range []string{
		"rate-limit", "rate limit", "ratelimit", "quota", "usage limit",
		"limit reached", "exceeded", "too many requests", "overloaded",
		"temporarily overloaded", "1305", "free-limit", "free usage",
	} {
		if strings.Contains(needle, sign) {
			return true
		}
	}
	return false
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
