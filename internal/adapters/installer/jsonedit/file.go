package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// BackupSuffix is appended to a file's name to keep its previous content.
const BackupSuffix = ".aurora-backup"

// bom is the byte order mark some Windows editors write.
var bom = []byte("\xef\xbb\xbf")

// document is a settings file as read from disk.
type document struct {
	path     string
	original []byte
	// data is the content without byte order mark, "{}" when empty.
	data   []byte
	exists bool
	strict bool
}

// load reads a settings file; a missing one reads as an empty object.
func load(path string) (document, error) {
	doc := document{path: path, data: []byte("{}"), strict: true}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, fmt.Errorf("read settings: %w", err)
	}
	doc.original, doc.exists = content, true
	if trimmed := bytes.TrimPrefix(content, bom); len(bytes.TrimSpace(trimmed)) > 0 {
		doc.data, doc.strict = trimmed, json.Valid(trimmed)
	}
	return doc, nil
}

// save indents compact JSON, backs up the previous content and replaces the
// file atomically, following symlinks and keeping the permission bits.
func (d document) save(compact []byte) error {
	var out bytes.Buffer
	if bytes.HasPrefix(d.original, bom) {
		out.Write(bom)
	}
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return fmt.Errorf("%s: format settings: %w", d.path, err)
	}
	out.WriteByte('\n')
	target, mode := d.path, fs.FileMode(0o600)
	if d.exists {
		resolved, err := filepath.EvalSymlinks(d.path)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", d.path, err)
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return fmt.Errorf("stat %s: %w", resolved, err)
		}
		target, mode = resolved, info.Mode().Perm()
		if err := replace(d.path+BackupSuffix, d.original, 0o600); err != nil {
			return fmt.Errorf("back up %s: %w", d.path, err)
		}
	} else if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	return replace(target, out.Bytes(), mode)
}

// replace writes data to a temporary file beside path and renames it over.
func replace(path string, data []byte, mode fs.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".aurora-*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
