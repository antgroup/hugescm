//go:build darwin

package worktree

import (
	"fmt"
	"os"
	"path/filepath"
)

func trashAvailable(abs string) bool {
	dir, err := trashRoot()
	if err != nil {
		return false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	src, err := os.Lstat(abs)
	if err != nil {
		return false
	}
	dst, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return sameDevice(src, dst)
}

func trashMove(abs string) error {
	dir, err := trashRoot()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(abs)
	name := base
	for n := 2; ; n++ {
		_, err := os.Lstat(filepath.Join(dir, name))
		if err == nil {
			name = fmt.Sprintf("%s.%d", base, n)
			continue
		}
		if os.IsNotExist(err) {
			break
		}
		return err
	}
	return os.Rename(abs, filepath.Join(dir, name))
}

func trashRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".Trash"), nil
}
