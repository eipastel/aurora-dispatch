package proc

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary play the worker and the process it forgets.
func TestMain(m *testing.M) {
	switch os.Getenv("PROC_TEST_ROLE") {
	case "worker":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "PROC_TEST_ROLE=forgotten")
		child.Stdout = os.Stdout
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		for range 300 { // Leave only once the child runs.
			if _, err := os.Stat(os.Getenv("PROC_TEST_FILE")); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	case "forgotten":
		for range 600 { // A minute, so a failed test leaves nothing for long.
			if f, err := os.OpenFile(os.Getenv("PROC_TEST_FILE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				_, _ = f.WriteString(".")
				_ = f.Close()
			}
			time.Sleep(100 * time.Millisecond)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRunDoesNotWaitForAForgottenProcess(t *testing.T) {
	beats := filepath.Join(t.TempDir(), "beats")
	cmd := exec.CommandContext(context.Background(), os.Args[0])
	cmd.Env = append(os.Environ(), "PROC_TEST_ROLE=worker", "PROC_TEST_FILE="+beats)
	Configure(cmd)
	cmd.WaitDelay = 2 * time.Second
	var got string
	started := time.Now()
	err := Run(cmd, "the answer", func(r io.Reader) error {
		data, err := io.ReadAll(r)
		got = string(data)
		return err
	})
	if err != nil || !strings.Contains(got, "the answer") {
		t.Errorf("output = %q, %v", got, err)
	}
	if took := time.Since(started); took > 50*time.Second {
		t.Errorf("run took %s", took)
	}
	size := func() int64 {
		info, err := os.Stat(beats)
		if err != nil {
			t.Fatalf("the forgotten process never ran: %v", err)
		}
		return info.Size()
	}
	time.Sleep(300 * time.Millisecond)
	before := size()
	time.Sleep(time.Second)
	if after := size(); after != before {
		t.Error("the forgotten process is still running")
	}
}
