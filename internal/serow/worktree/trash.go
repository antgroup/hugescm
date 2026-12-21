package worktree

// trash.go is the shared face of the platform trash: the Linux
// freedesktop home trash, macOS's ~/.Trash, and "not available" where
// this build has no implementation (the UI then falls back to a
// permanent delete after a destructive confirm).

import (
	"os"
	"path/filepath"
)

// TrashAvailable reports whether Trash can move root/rel to the
// platform's trash: the trash lives on the same filesystem and can be
// created. When false, the caller must offer the permanent delete.
func TrashAvailable(root, rel string) bool {
	rel, err := Rel(rel)
	if err != nil {
		return false
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(abs); err != nil {
		return false
	}
	return trashAvailable(abs)
}

// Trash moves root/rel to the platform trash, keeping the original
// path in the trash metadata where the platform records it.
func Trash(root, rel string) error {
	rel, err := Rel(rel)
	if err != nil {
		return err
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	return trashMove(abs)
}
