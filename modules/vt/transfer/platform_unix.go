//go:build unix

package transfer

import (
	"os"
	"syscall"
	"time"
)

func createFile(path string, mode uint32) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, os.FileMode(mode))
}

func linkCount(info os.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink) //nolint:unconvert // Stat_t field width differs across GOOS/GOARCH
	}
	return 1
}

func inodeKey(_ string, info os.FileInfo) (uint64, uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // Stat_t field width differs across GOOS/GOARCH
	}
	return 0, 0
}

func modeBits(info os.FileInfo) uint32 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint32(st.Mode & 0o7777) //nolint:unconvert // Stat_t field width differs across GOOS/GOARCH
	}
	return uint32(info.Mode().Perm())
}

func setMode(path string, mode uint32, symlink bool) error {
	if symlink {
		return nil
	}
	return os.Chmod(path, os.FileMode(mode))
}

func setTimes(path string, nanos int64, symlink bool) error {
	if symlink {
		return nil
	}
	t := time.Unix(0, nanos)
	return os.Chtimes(path, t, t)
}

func pathReadable(path string, info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	err := syscall.Access(path, 4)
	if err == nil {
		return true
	}
	return err == syscall.EINVAL || err == syscall.ENOTSUP
}
