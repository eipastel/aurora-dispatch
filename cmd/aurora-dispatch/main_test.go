package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestServerRefusesToRunInsideAWorker(t *testing.T) {
	t.Setenv(core.WorkerTaskEnv, "t_1")
	state := filepath.Join(t.TempDir(), "state")
	err := serve([]string{"-state-dir", state})
	if err == nil || !strings.Contains(err.Error(), "t_1") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Error("the refused server touched the state directory")
	}
}
