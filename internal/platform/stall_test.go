package platform

import (
	"testing"
	"time"
)

func TestStallTimeout(t *testing.T) {
	cases := []struct {
		name    string
		seconds *int
		want    time.Duration
		invalid bool
	}{
		{name: "absent", want: 20 * time.Minute},
		{name: "disabled", seconds: intPtr(0)},
		{name: "negative", seconds: intPtr(-1), want: -time.Second, invalid: true},
	}
	for _, c := range cases {
		cfg := File{Store: "memory", Runner: "fake", OpenCode: OpenCodeFile{StallTimeoutSeconds: c.seconds}}
		if got := cfg.StallTimeout(); got != c.want {
			t.Errorf("%s: stall timeout = %s, want %s", c.name, got, c.want)
		}
		if err := cfg.Validate(); (err != nil) != c.invalid {
			t.Errorf("%s: Validate = %v", c.name, err)
		}
	}
}
