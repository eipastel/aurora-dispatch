package claudecode

import (
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestRunFlagsOnlyProviderFailuresAsTransient(t *testing.T) {
	tests := []struct {
		mode   string
		status core.OutcomeStatus
		want   bool
	}{
		{"api-error", core.OutcomeFailed, true},
		{"bad-request", core.OutcomeFailed, false},
		{"limit", core.OutcomeLimitHit, false},
		{"ok", core.OutcomeCompleted, false},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			out := run(t, tt.mode, nil)
			if out.Status != tt.status || out.Transient != tt.want {
				t.Errorf("outcome = %s transient=%v (%s)", out.Status, out.Transient, out.Detail)
			}
		})
	}
}
