//go:build linux || darwin

// SharedMemory medium (t=s): payload is a POSIX shm name; read+unlink.
package crosswords

import (
	"os"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

// kittyShmNameMax is posix NAME_MAX; longer spellings die in shm_open.
const kittyShmNameMax = 255

// kittyShareMemoryBytes reads the POSIX shm object named by the payload.
func kittyShareMemoryBytes(cmd *kittyCommand) ([]byte, string) {
	// The payload bytes ARE the object name (base64 peeled off in parse).
	name := string(cmd.payload)
	if !utf8.ValidString(name) {
		return nil, "EINVAL: invalid data"
	}
	// Name shape: only clearly malformed forms refused; rest pass.
	if name == "" || name == "/" || len(name) > kittyShmNameMax {
		return nil, "EINVAL: invalid data"
	}
	if strings.IndexByte(name, 0) >= 0 {
		return nil, "EINVAL: invalid data"
	}
	// Cap the explicit S= read before open: hostile S=<huge> refuses early.
	if int64(cmd.size) > int64(kittyMaxGraphicBytes) {
		return nil, "E2BIG: image too large"
	}

	f, size, unlink, failMsg := openKittyShm(name)
	if f != nil {
		defer f.Close() // nolint:errcheck // best-effort
	}
	if unlink != nil {
		// Unlink unconditionally post-open; the client handed the object over.
		defer unlink() // nolint:errcheck // best-effort shm_unlink
	}
	if failMsg != "" {
		return nil, failMsg
	}

	if cmd.size > 0 {
		// S=[O=] reads exactly S bytes at offset; short object is malformed.
		data := make([]byte, int(cmd.size))
		if _, err := f.ReadAt(data, int64(cmd.offset)); err != nil {
			return nil, "EINVAL: invalid data"
		}
		return data, ""
	}
	// Whole object via the bounded reader, ceiling MAX_SIZE+1.
	data, over, err := kittyReadBounded(f, size, kittyMaxGraphicBytes+1)
	if err != nil {
		return nil, "EINVAL: invalid data"
	}
	if over || len(data) > kittyMaxGraphicBytes {
		return nil, "E2BIG: image too large"
	}
	return data, ""
}

// darwinSysShm{Open,Unlink}: xnu syscall numbers; stdlib lacks them.
const (
	darwinSysShmOpen   = 266
	darwinSysShmUnlink = 267
)

// openKittyShm opens the POSIX shm object, returns file/size/unlink.
func openKittyShm(name string) (f *os.File, size int, unlink func(), failMsg string) {
	if runtime.GOOS == "darwin" {
		// macOS: no fs spelling - raw syscall, O_RDONLY (0); mode unused.
		cname := append([]byte(name), 0) // NUL-terminated C string
		fd, _, errno := syscall.Syscall(darwinSysShmOpen,
			uintptr(unsafe.Pointer(&cname[0])), uintptr(syscall.O_RDONLY), 0)
		if errno != 0 {
			return nil, 0, nil, "ENOENT: file not found"
		}
		//nolint:errcheck // best-effort cleanup
		unlink = func() { syscall.Syscall(darwinSysShmUnlink, uintptr(unsafe.Pointer(&cname[0])), 0, 0) }
		f = os.NewFile(fd, "kitty-shm:"+name)
	} else {
		// Linux: open+remove on /dev/shm IS shm_open+shm_unlink.
		trimmed := strings.TrimLeft(name, "/")
		if trimmed == "" || strings.IndexByte(trimmed, '/') >= 0 {
			return nil, 0, nil, "EINVAL: invalid data"
		}
		var err error
		f, err = os.Open("/dev/shm/" + trimmed)
		if err != nil {
			return nil, 0, nil, "ENOENT: file not found"
		}
		unlink = func() { _ = os.Remove("/dev/shm/" + trimmed) } // best-effort cleanup
	}
	st, err := f.Stat()
	if err != nil {
		return f, 0, unlink, "EINVAL: invalid data"
	}
	return f, int(st.Size()), unlink, ""
}
