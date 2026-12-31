//go:build !unix && !windows

package transfer

import (
	"os"
	"time"
)

func createFile(path string, mode uint32) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(mode))
}

func linkCount(os.FileInfo) uint64 { return 1 }

func inodeKey(string, os.FileInfo) (uint64, uint64) { return 0, 0 }

func modeBits(os.FileInfo) uint32 { return 0o644 }

func setMode(path string, mode uint32, symlink bool) error {
	if symlink {
		return nil
	}
	_ = os.Chmod(path, os.FileMode(mode))
	return nil
}

func setTimes(path string, nanos int64, symlink bool) error {
	if symlink {
		return nil
	}
	t := time.Unix(0, nanos)
	return os.Chtimes(path, t, t)
}

func pathReadable(string, os.FileInfo) bool { return true }
