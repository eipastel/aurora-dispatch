package opencode

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestTheLastErrorEventDecidesWhetherAFailureIsTransient(t *testing.T) {
	event := func(message, status string) string {
		return `{"type":"error","error":{"type":"provider.error","message":"` + message + `","status":` + status + `}}` + "\n"
	}
	blocked, missing := event("Provider blocked the response", "0"), event("model not found", "404")
	exit := errors.New("exit status 1")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name    string
		events  string
		ctx     context.Context
		waitErr error
		status  core.OutcomeStatus
		want    bool
	}{
		{"status", event("oops", "503"), context.Background(), exit, core.OutcomeFailed, true},
		{"text", missing + blocked, context.Background(), exit, core.OutcomeFailed, true},
		{"last wins", blocked + missing, context.Background(), exit, core.OutcomeFailed, false},
		{"no event", "", context.Background(), exit, core.OutcomeFailed, false},
		{"limit", event("rate limit: bad gateway", "429"), context.Background(), exit, core.OutcomeLimitHit, false},
		{"completed", blocked, context.Background(), nil, core.OutcomeCompleted, false},
		{"cancelled", blocked, cancelled, exit, core.OutcomeFailed, false},
	}
	for _, tt := range tests {
		s := newStream(strings.NewReader(tt.events), "a/b", t.TempDir())
		if err := s.pump(); err != nil {
			t.Fatalf("%s: pump: %v", tt.name, err)
		}
		out, err := New(Config{}, nil).classify(tt.ctx, core.RunnerSpec{}, s.outcome(), runResult{stream: s, waitErr: tt.waitErr})
		if err != nil || out.Status != tt.status || out.Transient != tt.want {
			t.Errorf("%s: outcome = %s transient=%v, %v", tt.name, out.Status, out.Transient, err)
		}
	}
}
