//go:build windows

package conosta

import (
	"golang.org/x/sys/windows"
)

// reparseDataBufferMax is MAXIMUM_REPARSE_DATA_BUFFER_SIZE (16 KiB).
const reparseDataBufferMax = 16 * 1024

// AppExecLink answers path's MSIX app-execution-alias payload; ok=false for a plain executable, another reparse kind, or a missing file. The handle opens the reparse point itself (FILE_FLAG_OPEN_REPARSE_POINT), so the alias is never followed.
func AppExecLink(path string) (AppExecLinkInfo, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return AppExecLinkInfo{}, false
	}
	h, err := windows.CreateFile(p, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return AppExecLinkInfo{}, false
	}
	defer windows.CloseHandle(h) //nolint:errcheck
	buf := make([]byte, reparseDataBufferMax)
	var n uint32
	if err := windows.DeviceIoControl(h, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &buf[0], uint32(len(buf)), &n, nil); err != nil {
		return AppExecLinkInfo{}, false
	}
	if int(n) > len(buf) {
		return AppExecLinkInfo{}, false
	}
	return parseAppExecLink(buf[:n])
}
