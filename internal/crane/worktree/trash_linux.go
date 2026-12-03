//go:build linux

package worktree

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// trashRoot names the freedesktop home trash: $XDG_DATA_HOME/Trash,
// falling back to ~/.local/share/Trash.
func trashRoot() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "Trash"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "Trash"), nil
}

func trashAvailable(abs string) bool {
	root, err := trashRoot()
	if err != nil {
		return false
	}
	files := filepath.Join(root, "files")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Join(root, "info"), 0o700); err != nil {
		return false
	}
	src, err := os.Lstat(abs)
	if err != nil {
		return false
	}
	dst, err := os.Stat(files)
	if err != nil {
		return false
	}
	return sameDevice(src, dst)
}

func trashMove(abs string) error {
	root, err := trashRoot()
	if err != nil {
		return err
	}
	files, info := filepath.Join(root, "files"), filepath.Join(root, "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	base := filepath.Base(abs)
	name := base
	for n := 2; ; n++ {
		if !trashNameTaken(files, info, name) {
			break
		}
		name = fmt.Sprintf("%s.%d", base, n)
	}
	// The spec asks for the info file first, then the move; a failed
	// move takes the info file back out.
	infoPath := filepath.Join(info, name+".trashinfo")
	body := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: abs}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
	if err := os.WriteFile(infoPath, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Rename(abs, filepath.Join(files, name)); err != nil {
		_ = os.Remove(infoPath)
		return err
	}
	return nil
}

func trashNameTaken(files, info, name string) bool {
	if _, err := os.Lstat(filepath.Join(files, name)); err == nil {
		return true
	}
	if _, err := os.Lstat(filepath.Join(info, name+".trashinfo")); err == nil {
		return true
	}
	return false
}
