package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// maxDownload bounds what is read into memory, far above a real release.
const maxDownload = 200 << 20

// latest returns the version of the latest release. The page redirects to it,
// which needs no API and so has no request quota.
func (u *Updater) latest(ctx context.Context) (string, error) {
	res, err := u.get(ctx, u.cfg.Releases+"/latest")
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	tag := path.Base(res.Request.URL.Path)
	version := strings.TrimPrefix(tag, "v")
	if _, ok := parseVersion(version); !ok {
		return "", fmt.Errorf("the latest release has no usable version: %q", tag)
	}
	return version, nil
}

// download returns the binary of a release for this machine, after checking
// the archive against the published checksum.
func (u *Updater) download(ctx context.Context, version string) ([]byte, error) {
	extension := ".tar.gz"
	if u.cfg.OS == "windows" {
		extension = ".zip"
	}
	asset := fmt.Sprintf("aurora-dispatch_%s_%s_%s%s", version, u.cfg.OS, u.cfg.Arch, extension)
	base := u.cfg.Releases + "/download/v" + version + "/"
	sums, err := u.read(ctx, base+"checksums.txt")
	if err != nil {
		return nil, err
	}
	want := checksumOf(string(sums), asset)
	if want == "" {
		return nil, fmt.Errorf("no checksum is published for %s", asset)
	}
	archive, err := u.read(ctx, base+asset)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(archive); !strings.EqualFold(hex.EncodeToString(got[:]), want) {
		return nil, fmt.Errorf("the checksum of %s does not match; nothing was installed", asset)
	}
	if u.cfg.OS == "windows" {
		return fromZip(archive, "aurora-dispatch.exe")
	}
	return fromTarGz(archive, "aurora-dispatch")
}

// get requests a URL and rejects any answer but 200.
func (u *Updater) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aurora-dispatch-updater")
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("get %s: %s", url, res.Status)
	}
	return res, nil
}

// read downloads a whole file.
func (u *Updater) read(ctx context.Context, url string) ([]byte, error) {
	res, err := u.get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	content, err := readBounded(res.Body)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	return content, nil
}

// readBounded reads everything, up to maxDownload.
func readBounded(r io.Reader) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
	if err == nil && len(content) > maxDownload {
		return nil, errors.New("the file is too large")
	}
	return content, err
}

// checksumOf finds the checksum of a file in "<sum>  <name>" lines.
func checksumOf(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == name {
			return fields[0]
		}
	}
	return ""
}

// fromZip returns one file of a zip archive.
func fromZip(archive []byte, name string) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("open the release archive: %w", err)
	}
	file, err := reader.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open the release archive: %w", err)
	}
	defer func() { _ = file.Close() }()
	return readBounded(file)
}

// fromTarGz returns one file of a tar.gz archive.
func fromTarGz(archive []byte, name string) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("open the release archive: %w", err)
	}
	reader := tar.NewReader(unzipped)
	for {
		header, err := reader.Next()
		if err != nil {
			return nil, fmt.Errorf("find %s in the release archive: %w", name, err)
		}
		if path.Clean(header.Name) == name {
			return readBounded(reader)
		}
	}
}

// parseVersion reads a release version, X.Y.Z. Anything else, such as "dev"
// or a pre-release, is not one.
func parseVersion(version string) (parts [3]int, ok bool) {
	fields := strings.Split(version, ".")
	if len(fields) != len(parts) {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.ParseUint(field, 10, 31)
		if err != nil {
			return parts, false
		}
		parts[i] = int(n)
	}
	return parts, true
}

// newer reports whether a is a later release than b.
func newer(a, b string) bool {
	left, okLeft := parseVersion(a)
	right, okRight := parseVersion(b)
	if !okLeft || !okRight {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return left[i] > right[i]
		}
	}
	return false
}
