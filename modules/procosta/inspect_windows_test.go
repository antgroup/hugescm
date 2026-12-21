//go:build windows

package procosta

import (
	"testing"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// writeProcEntry writes one list node at off; nameOff must not overlap the node.
func writeProcEntry(buf []byte, off, nameOff uintptr, spi windows.SYSTEM_PROCESS_INFORMATION, name string) {
	u := utf16.Encode([]rune(name))
	for i, v := range u {
		*(*uint16)(unsafe.Pointer(&buf[nameOff+uintptr(i)*2])) = v
	}
	spi.ImageName = windows.NTUnicodeString{
		Length:        uint16(len(u) * 2),
		MaximumLength: uint16(len(u) * 2),
		Buffer:        (*uint16)(unsafe.Pointer(&buf[nameOff])),
	}
	*(*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[off])) = spi
}

func TestParseProcessList(t *testing.T) {
	frame := unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{})
	buf := make([]byte, frame*2+128)
	writeProcEntry(buf, 0, frame*2, windows.SYSTEM_PROCESS_INFORMATION{
		NextEntryOffset:              uint32(frame),
		CreateTime:                   42,
		UniqueProcessID:              100,
		InheritedFromUniqueProcessID: 1,
	}, "cmd.exe")
	writeProcEntry(buf, frame, frame*2+64, windows.SYSTEM_PROCESS_INFORMATION{
		CreateTime:                   43,
		UniqueProcessID:              200,
		InheritedFromUniqueProcessID: 100,
	}, "claude.exe")

	procs := parseProcessList(buf)
	if len(procs) != 2 {
		t.Fatalf("parseProcessList returned %d entries, want 2", len(procs))
	}
	if want := (procEntry{pid: 100, parent: 1, start: 42, name: "cmd"}); procs[0] != want {
		t.Fatalf("entry 0 = %+v, want %+v", procs[0], want)
	}
	if want := (procEntry{pid: 200, parent: 100, start: 43, name: "claude"}); procs[1] != want {
		t.Fatalf("entry 1 = %+v, want %+v", procs[1], want)
	}
}
