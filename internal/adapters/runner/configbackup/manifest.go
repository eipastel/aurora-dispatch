package configbackup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// manifestName is the file of a backup folder that describes it.
const manifestName = "manifest.json"

// File is a workspace file to replace while held.
type File struct {
	// Path is relative to the workspace, slash separated.
	Path string
	// Content is what the file holds during the run; nil means the file must
	// not exist.
	Content []byte
}

// state is the presence and content of one file.
type state struct {
	Exists bool   `json:"exists"`
	Data   []byte `json:"data,omitempty"`
}

func (s state) equals(o state) bool {
	return s.Exists == o.Exists && bytes.Equal(s.Data, o.Data)
}

type entry struct {
	Path      string `json:"path"`
	Original  state  `json:"original"`
	Installed state  `json:"installed"`
}

type manifest struct {
	Workspace string  `json:"workspace"`
	Files     []entry `json:"files"`
}

// create saves the originals of the files in dir, atomically, before the
// workspace is touched.
func create(dir, workspace string, files []File) (*manifest, error) {
	m := &manifest{Workspace: workspace}
	for _, f := range files {
		original, err := read(filepath.Join(workspace, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, err
		}
		installed := state{Exists: f.Content != nil, Data: f.Content}
		m.Files = append(m.Files, entry{Path: f.Path, Original: original, Installed: installed})
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("configbackup: encode manifest: %w", err)
	}
	// The originals may hold keys: only the owner may read the backup.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("configbackup: create backup: %w", err)
	}
	tmp := filepath.Join(dir, manifestName+".tmp")
	if err := writeSynced(tmp, data); err != nil {
		return nil, fmt.Errorf("configbackup: write manifest: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, manifestName)); err != nil {
		return nil, fmt.Errorf("configbackup: save manifest: %w", err)
	}
	return m, nil
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

// load reads the manifest of a backup folder.
func load(dir string) (*manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, fmt.Errorf("configbackup: read manifest: %w", err)
	}
	m := &manifest{}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("configbackup: decode manifest in %s: %w", dir, err)
	}
	return m, nil
}

func read(path string) (state, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state{}, nil
	}
	if err != nil {
		return state{}, fmt.Errorf("configbackup: read %s: %w", path, err)
	}
	return state{Exists: true, Data: data}, nil
}

func write(path string, s state) error {
	if !s.Exists {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("configbackup: remove %s: %w", path, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("configbackup: restore folder: %w", err)
	}
	if err := os.WriteFile(path, s.Data, 0o644); err != nil {
		return fmt.Errorf("configbackup: write %s: %w", path, err)
	}
	return nil
}

// install puts the replacement in place wherever the original still is. It
// is safe to repeat, and leaves files edited during another task's run.
func (m *manifest) install() error {
	for _, e := range m.Files {
		path := filepath.Join(m.Workspace, filepath.FromSlash(e.Path))
		now, err := read(path)
		if err != nil {
			return err
		}
		if now.equals(e.Installed) || (now.Exists && !now.equals(e.Original)) {
			continue
		}
		if err := write(path, e.Installed); err != nil {
			return err
		}
	}
	return nil
}

// saveEdited copies to dir every file that holds neither the replacement nor
// the original, because the originals are about to overwrite it. It returns
// dir, or "" when no file was edited.
func (m *manifest) saveEdited(dir string) (string, error) {
	saved := ""
	for _, e := range m.Files {
		now, err := read(filepath.Join(m.Workspace, filepath.FromSlash(e.Path)))
		if err != nil {
			return "", err
		}
		if !now.Exists || now.equals(e.Installed) || now.equals(e.Original) {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(e.Path))
		// It may hold keys: only the owner may read it.
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", fmt.Errorf("configbackup: save edited file: %w", err)
		}
		if err := writeSynced(target, now.Data); err != nil {
			return "", fmt.Errorf("configbackup: save edited file: %w", err)
		}
		saved = dir
	}
	return saved, nil
}

// restore puts the originals back. When guarded, a file that holds neither
// the replacement nor the original was edited: it is left and reported.
func (m *manifest) restore(guarded bool) (edited bool, err error) {
	var errs []error
	for _, e := range m.Files {
		path := filepath.Join(m.Workspace, filepath.FromSlash(e.Path))
		if guarded {
			now, err := read(path)
			switch {
			case err != nil:
				errs = append(errs, err)
				continue
			case now.equals(e.Original):
				continue
			case now.Exists && !now.equals(e.Installed):
				edited = true
				continue
			}
		}
		errs = append(errs, write(path, e.Original))
	}
	return edited, errors.Join(errs...)
}
