// Package fsutil provides the atomic file replacement Serow's state
// files share.
package fsutil

import (
	"os"
	"path/filepath"
)

// WriteFileAtomic replaces path with data through a same-directory temp
// file: written, chmodded, flushed, closed and renamed over the target.
// A failed step leaves the previous file untouched.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	return WriteFileAtomicChecked(path, data, mode, nil)
}

// WriteFileAtomicChecked is WriteFileAtomic with a guard that runs after
// the temp file is durable and before the rename. A non-nil error
// refuses the replacement.
func WriteFileAtomicChecked(path string, data []byte, mode os.FileMode, beforeRename func() error) error {
	if mode == 0 {
		mode = 0o644
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".serow-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // a no-op once the rename lands
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return err
		}
	}
	return os.Rename(tmpName, path)
}
