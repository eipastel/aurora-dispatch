package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// newVersionEnv is the version a downloaded binary reports in these tests.
const newVersionEnv = "SELFUPDATE_TEST_NEW_VERSION"

// TestMain lets copies of the test binary play the server: a downloaded one
// takes its version from the environment, the installed one from the file next
// to it.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		version := os.Getenv(newVersionEnv)
		if !strings.HasSuffix(os.Args[0], ".new.exe") {
			content, err := os.ReadFile(os.Args[0] + ".version")
			if err != nil {
				os.Exit(1)
			}
			version = string(content)
		}
		fmt.Println("aurora-dispatch", version)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// releases serves one release and counts the requests.
type releases struct {
	version  string
	archive  []byte
	checksum string
	requests int
}

func (r *releases) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.requests++
	switch path := req.URL.Path; {
	case path == "/latest":
		http.Redirect(w, req, "/tag/v"+r.version, http.StatusFound)
	case strings.HasPrefix(path, "/tag/"):
	case strings.HasSuffix(path, "/checksums.txt"):
		for _, end := range []string{"zip", "tar.gz"} {
			_, _ = fmt.Fprintf(w, "%s  aurora-dispatch_%s_%s_%s.%s\n", r.checksum, r.version, runtime.GOOS, runtime.GOARCH, end)
		}
	default:
		_, _ = w.Write(r.archive)
	}
}

// pack builds the archive of this system around a copy of the test binary.
func pack(t *testing.T) []byte {
	t.Helper()
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if runtime.GOOS == "windows" {
		z := zip.NewWriter(&b)
		w, err := z.CreateHeader(&zip.FileHeader{Name: "aurora-dispatch.exe"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Write(binary)
		if err = errors.Join(err, z.Close()); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	g, _ := gzip.NewWriterLevel(&b, gzip.NoCompression)
	w := tar.NewWriter(g)
	err = w.WriteHeader(&tar.Header{Name: "aurora-dispatch", Mode: 0o755, Size: int64(len(binary))})
	_, writeErr := w.Write(binary)
	if err = errors.Join(err, writeErr, w.Close(), g.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// installedAt is when the binary of a test was installed.
var installedAt = time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)

// setup installs version current and publishes version latest.
func setup(t *testing.T, current, latest string) (*Updater, *releases) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "aurora-dispatch.exe")
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(os.WriteFile(target, binary, 0o755), os.Chtimes(target, installedAt, installedAt),
		os.WriteFile(target+".version", []byte(current), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(newVersionEnv, latest)
	r := &releases{version: latest, archive: pack(t)}
	r.checksum = fmt.Sprintf("%x", sha256.Sum256(r.archive))
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return New(Config{
		Executable: target, Version: current, StateDir: t.TempDir(),
		Releases: server.URL, OS: runtime.GOOS, Arch: runtime.GOARCH,
	}, slog.New(slog.DiscardHandler)), r
}

// replaced reports whether another binary was installed.
func replaced(t *testing.T, u *Updater) bool {
	t.Helper()
	info, err := os.Stat(u.cfg.Executable)
	if err != nil {
		t.Fatal(err)
	}
	return !info.ModTime().Equal(installedAt)
}

func TestNow(t *testing.T) {
	tests := []struct {
		name            string
		current, latest string
		change          func(*testing.T, *releases)
		want, wantErr   string
	}{
		{name: "newer release", current: "0.1.9", latest: "0.1.10", want: "0.1.10"},
		{name: "same release", current: "0.1.9", latest: "0.1.9"},
		{name: "never goes back", current: "0.2.0", latest: "0.1.10"},
		{name: "built from source", current: "dev", latest: "0.1.10", wantErr: "not a published release"},
		{name: "wrong checksum", current: "0.1.9", latest: "0.1.10", wantErr: "does not match",
			change: func(_ *testing.T, r *releases) { r.checksum = strings.Repeat("0", 64) }},
		{name: "wrong binary", current: "0.1.9", latest: "0.1.10", wantErr: "says it is 0.0.1",
			change: func(t *testing.T, _ *releases) { t.Setenv(newVersionEnv, "0.0.1") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, r := setup(t, tt.current, tt.latest)
			if tt.change != nil {
				tt.change(t, r)
			}
			got, err := u.Now(context.Background())
			if got != tt.want {
				t.Errorf("installed = %q, want %q", got, tt.want)
			}
			if (err == nil) != (tt.wantErr == "") || err != nil && !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
			if got := replaced(t, u); got != (tt.want != "") {
				t.Errorf("binary replaced = %v", got)
			}
			left, _ := filepath.Glob(filepath.Join(filepath.Dir(u.cfg.Executable), "*.new.exe"))
			if len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// Many server processes share one state directory, and most checks find
// nothing: only one of them may ask, once per interval, failed or not.
func TestAutoChecksOncePerInterval(t *testing.T) {
	u, r := setup(t, "0.1.9", "0.1.9")
	clock := time.Now()
	u.now = func() time.Time { return clock }
	steps := []struct {
		name    string
		after   time.Duration
		version string
		asks    bool
		wantErr bool
	}{
		{"first", 0, "0.1.9", true, false},
		{"again at once", time.Minute, "0.1.9", false, false},
		{"next interval, broken release", checkInterval, "nonsense", true, true},
		{"not retried at once", time.Minute, "0.1.9", false, false},
	}
	for _, step := range steps {
		clock = clock.Add(step.after)
		r.requests, r.version = 0, step.version
		if _, err := u.Auto(context.Background()); (err != nil) != step.wantErr {
			t.Errorf("%s: error = %v", step.name, err)
		}
		if asked := r.requests > 0; asked != step.asks {
			t.Errorf("%s: asked = %v, want %v", step.name, asked, step.asks)
		}
	}
}

func TestAutoLeavesASourceBuildAlone(t *testing.T) {
	u, r := setup(t, "dev", "0.1.10")
	if _, err := u.Auto(context.Background()); err != nil || r.requests != 0 {
		t.Errorf("error = %v, requests = %d", err, r.requests)
	}
}

func TestNewer(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"0.1.10", "0.1.9", true},
		{"1.0.0", "0.9.9", true},
		{"0.1.9", "0.1.10", false},
		{"0.1.9", "0.1.9", false},
		{"0.2.0-rc.1", "0.1.9", false},
		{"0.1.9", "dev", false},
	}
	for _, tt := range tests {
		if got := newer(tt.a, tt.b); got != tt.want {
			t.Errorf("newer(%s, %s) = %v", tt.a, tt.b, got)
		}
	}
}
