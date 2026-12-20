//go:build windows

package proc

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"
)

// A cancel must stop the launcher's children too: before the fix the child
// kept the output pipe open and Wait blocked for the child's whole lifetime.
func TestCancelStopsChildProcessTree(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd", "/c", "ping -n 120 127.0.0.1")
	var out bytes.Buffer
	cmd.Stdout = &out
	Configure(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	started := time.Now()
	cancel()
	_ = cmd.Wait()
	// Well under WaitDelay: the tree is killed, not waited out.
	if took := time.Since(started); took > WaitDelay-3*time.Second {
		t.Errorf("cancel took %s; the child process was not killed", took)
	}
}
