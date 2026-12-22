package cursor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycle(t *testing.T) {
	home, ctx := t.TempDir(), context.Background()
	in := New(home)
	if in.Detected() {
		t.Fatal("detected without ~/.cursor")
	}
	if err := os.Mkdir(filepath.Join(home, ".cursor"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !in.Detected() {
		t.Fatal("not detected")
	}
	for _, command := range []string{"old", "new", "new"} {
		if err := in.Install(ctx, command); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := in.Registered(ctx); got != command || !ok || err != nil {
			t.Fatalf("registered = %q %v %v", got, ok, err)
		}
	}
	for range 2 {
		if err := in.Uninstall(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := in.Registered(ctx); ok {
		t.Error("still registered")
	}
}
