//go:build windows

package transfer

import (
	"os"
	"syscall"
	"time"
)

func createFile(path string, mode uint32) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(mode))
}

func linkCount(os.FileInfo) uint64 { return 1 }

func inodeKey(path string, info os.FileInfo) (uint64, uint64) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, 0
	}
	defer syscall.CloseHandle(h)
	var data syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &data); err != nil {
		return 0, 0
	}
	ino := uint64(data.FileIndexHigh)<<32 | uint64(data.FileIndexLow)
	return uint64(data.VolumeSerialNumber), ino
}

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
