package setup

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// errInvalid marks a rejected request.
var errInvalid = task.ErrInvalidArgument

// Limits that keep a keys file from being anything but a list of keys.
const (
	maxKeysFileBytes = 64 * 1024
	maxKeyLength     = 512
)

// envName matches an environment variable name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ReadKeys collects the keys of one provider from its file and variables.
func ReadKeys(source platform.CredentialFile) ([]string, error) {
	var keys []string
	if source.KeysFile != "" {
		fromFile, err := readKeysFile(source.KeysFile)
		if err != nil {
			return nil, err
		}
		keys = append(keys, fromFile...)
	}
	for _, name := range source.KeysEnv {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			keys = append(keys, value)
		}
	}
	return keys, nil
}

// readKeysFile reads one key per line, skipping blanks and # comments.
func readKeysFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open keys file: %w", err)
	}
	defer func() { _ = f.Close() }()
	var keys []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		keys = append(keys, line)
	}
	return keys, scanner.Err()
}

// checkKeysFile rejects a path that is not a plain list of keys inside the
// user's home: a key goes to the provider as a credential, so a tool must not
// be able to point it at an arbitrary private file.
func checkKeysFile(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%w: keys_file must be an absolute path", errInvalid)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(home, filepath.Clean(path))
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%w: keys_file must be inside your home folder", errInvalid)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%w: keys_file: %v", errInvalid, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxKeysFileBytes {
		return fmt.Errorf("%w: keys_file must be a small text file", errInvalid)
	}
	keys, err := readKeysFile(path)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return fmt.Errorf("%w: keys_file has no keys", errInvalid)
	}
	for _, k := range keys {
		if len(k) > maxKeyLength || strings.ContainsAny(k, " \t") {
			return fmt.Errorf("%w: keys_file must hold one key per line, without spaces", errInvalid)
		}
	}
	return nil
}
