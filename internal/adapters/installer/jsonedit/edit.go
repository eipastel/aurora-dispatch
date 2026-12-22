// Package jsonedit changes one entry of another program's JSON settings file
// and leaves everything else as it was: keys, their order and value bytes.
// Files that are not strict JSON are never rewritten.
package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// errNotStrict marks a file that cannot be rewritten without losing content.
var errNotStrict = errors.New("not strict JSON (comments or trailing commas)")

// Entry locates one entry of a settings file.
type Entry struct {
	// File is the settings file.
	File string
	// Path is the chain of keys leading to the entry.
	Path []string
}

// Get returns the value of the entry, false when the file or the entry does
// not exist. A file that is not strict JSON is an error only when it
// mentions the entry's key; otherwise the entry cannot be in it.
func (e Entry) Get() (json.RawMessage, bool, error) {
	doc, err := load(e.File)
	if err != nil {
		return nil, false, err
	}
	if !doc.strict {
		if !e.mentioned(doc.data) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%s: %w; check the %q entry by hand", e.File, errNotStrict, e.key())
	}
	value := json.RawMessage(doc.data)
	for _, key := range e.Path {
		obj, err := parseObject(value)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", e.File, err)
		}
		i := obj.find(key)
		if i < 0 {
			return nil, false, nil
		}
		value = obj[i].value
	}
	return value, true, nil
}

// Set writes the entry, creating the file and the parent objects as needed.
// hint tells how to do it by hand when the file cannot be rewritten.
func (e Entry) Set(value any, hint string) error {
	doc, err := load(e.File)
	if err != nil {
		return err
	}
	if !doc.strict {
		return fmt.Errorf("%s: %w; nothing was changed, %s", e.File, errNotStrict, hint)
	}
	raw, err := encode(value)
	if err != nil {
		return err
	}
	out, changed, err := set(doc.data, e.Path, raw)
	if err != nil {
		return fmt.Errorf("%s: %w; nothing was changed, %s", e.File, err, hint)
	}
	if !changed {
		return nil
	}
	return doc.save(out)
}

// Delete removes the entry. An absent file or entry is not an error.
func (e Entry) Delete(hint string) error {
	doc, err := load(e.File)
	if err != nil {
		return err
	}
	if !doc.strict {
		if !e.mentioned(doc.data) {
			return nil
		}
		return fmt.Errorf("%s: %w; nothing was changed, %s", e.File, errNotStrict, hint)
	}
	out, changed, err := remove(doc.data, e.Path)
	if err != nil {
		return fmt.Errorf("%s: %w; nothing was changed, %s", e.File, err, hint)
	}
	if !changed {
		return nil
	}
	return doc.save(out)
}

// key is the last key of the path.
func (e Entry) key() string { return e.Path[len(e.Path)-1] }

// mentioned reports whether the file text names the entry's key.
func (e Entry) mentioned(data []byte) bool { return bytes.Contains(data, []byte(e.key())) }

// set returns data with raw stored at path.
func set(data []byte, path []string, raw []byte) ([]byte, bool, error) {
	obj, err := parseObject(data)
	if err != nil {
		return nil, false, err
	}
	i := obj.find(path[0])
	if len(path) > 1 {
		child := []byte("{}")
		if i >= 0 {
			child = obj[i].value
		}
		next, changed, err := set(child, path[1:], raw)
		if err != nil || !changed {
			return data, false, err
		}
		raw = next
	} else if i >= 0 && same(obj[i].value, raw) {
		return data, false, nil
	}
	if i < 0 {
		obj = append(obj, member{key: path[0], value: raw})
	} else {
		obj[i].value = raw
	}
	out, err := obj.bytes()
	return out, true, err
}

// remove returns data without the entry at path.
func remove(data []byte, path []string) ([]byte, bool, error) {
	obj, err := parseObject(data)
	if err != nil {
		return nil, false, err
	}
	i := obj.find(path[0])
	if i < 0 {
		return data, false, nil
	}
	if len(path) > 1 {
		next, changed, err := remove(obj[i].value, path[1:])
		if err != nil || !changed {
			return data, false, err
		}
		obj[i].value = next
	} else {
		kept := obj[:0]
		for _, m := range obj {
			if m.key != path[0] {
				kept = append(kept, m)
			}
		}
		obj = kept
	}
	out, err := obj.bytes()
	return out, true, err
}

// same compares two JSON values ignoring insignificant space.
func same(a, b []byte) bool {
	var left, right bytes.Buffer
	if json.Compact(&left, a) != nil || json.Compact(&right, b) != nil {
		return false
	}
	return bytes.Equal(left.Bytes(), right.Bytes())
}
