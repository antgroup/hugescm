//go:build linux || darwin

package worktree

import (
	"os"
	"syscall"
)

// sameDevice reports whether two files live on the same filesystem, so
// a rename into the trash cannot fail with EXDEV.
func sameDevice(a, b os.FileInfo) bool {
	sa, ok := a.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	sb, ok := b.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return sa.Dev == sb.Dev
}
