package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// env is one isolated CLI installation: its own home, state directory and
// configuration file.
type env struct {
	state, config string
}

func newEnv(t *testing.T) env {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	state := t.TempDir()
	return env{state: state, config: filepath.Join(state, "config.json")}
}

// run calls a command with the isolation flags and returns what it printed.
func (e env) run(t *testing.T, command func([]string) error, args ...string) (string, error) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	real := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = real }()
	runErr := command(append(args, "--config", e.config, "--state-dir="+e.state))
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data), runErr
}

// useFakeHarness points the configuration at a built fake opencode.
func (e env) useFakeHarness(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "opencode")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	// The build needs the real home for its cache, so newEnv's is undone.
	build := exec.Command("go", "build", "-o", bin, "./testdata/fakeopencode")
	build.Env = buildEnv
	if msg, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake opencode: %v\n%s", err, msg)
	}
	cfg := platform.Default()
	cfg.OpenCode.Binary = bin
	if err := platform.Save(e.config, cfg); err != nil {
		t.Fatal(err)
	}
}

// buildEnv is the environment before any test replaces the home directory.
var buildEnv = os.Environ()
