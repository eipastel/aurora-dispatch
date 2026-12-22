package installed

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMain lets a copy of the test binary play the installed server. Its
// version is what stands in the file next to it.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		version, err := os.ReadFile(os.Args[0] + ".version")
		if err != nil {
			os.Exit(1)
		}
		fmt.Println("aurora-dispatch", string(version))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// install copies the test binary to path as the given version.
func install(t *testing.T, path, version string, at time.Time) {
	t.Helper()
	src, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	// Installers write a new file. Rewriting one that already ran gets it
	// killed on macOS, whose code signature checks are cached per file.
	_ = os.Remove(path) // Absent the first time.
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".version", []byte(version), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aurora-dispatch.exe")
	start := time.Now().Add(-time.Hour)
	install(t, path, "1.0.0", start)
	b := New(path, "1.0.0")
	steps := []struct {
		name   string
		change func()
		want   string
	}{
		{"nothing changed", func() {}, ""},
		{"updated", func() { install(t, path, "1.0.1", start.Add(time.Minute)) }, "1.0.1"},
		{"asked again", func() {}, "1.0.1"},
		{"same version installed again", func() { install(t, path, "1.0.0", start.Add(2*time.Minute)) }, ""},
		{"uninstalled", func() { _ = os.Remove(path) }, ""},
	}
	for _, step := range steps {
		step.change()
		if got := b.Replacement(context.Background()); got != step.want {
			t.Errorf("%s: replacement = %q, want %q", step.name, got, step.want)
		}
	}
}
