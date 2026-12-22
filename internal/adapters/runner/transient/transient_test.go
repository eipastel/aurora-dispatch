package transient_test

import (
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/transient"
)

func TestIs(t *testing.T) {
	tests := []struct {
		status int
		text   string
		want   bool
	}{
		{500, "", true},
		{502, "", true},
		{503, "", true},
		{504, "", true},
		{520, "", true},
		{529, "", true},
		{408, "", true},
		{0, "ECONNRESET: The socket connection was closed unexpectedly. For more information, pass `verbose: true` in the second argument to fetch()", true},
		{0, "Provider blocked the response", true},
		{0, "connect ETIMEDOUT 10.0.0.1:443", true},
		{0, "connect ECONNREFUSED", true},
		{0, "getaddrinfo ENOTFOUND api.example.com", true},
		{0, "getaddrinfo EAI_AGAIN", true},
		{0, "write EPIPE", true},
		{0, "socket hang up", true},
		{0, "Connection reset by peer", true},
		{0, "API Error: Connection error.", true},
		{0, "TypeError: fetch failed", true},
		{0, "Network Error", true},
		{0, "Bad Gateway", true},
		{0, "Service Unavailable", true},
		{0, "Gateway Timeout", true},
		{200, "Internal server error", true},
		{400, "", false},
		{401, "invalid api key", false},
		{403, "forbidden", false},
		{404, "model not found", false},
		{400, "connection error", false},
		{501, "", false},
		{0, "wrong model: x/y", false},
		{0, "prompt is too long: context length exceeded", false},
		{0, "exit status 1", false},
		{0, "wrote 500 lines, then stopped at 503", false},
		{0, "FileNotFoundError: out.txt", false},
		{0, "", false},
	}
	for _, tt := range tests {
		if got := transient.Is(tt.status, tt.text); got != tt.want {
			t.Errorf("Is(%d, %q) = %v, want %v", tt.status, tt.text, got, tt.want)
		}
	}
}
