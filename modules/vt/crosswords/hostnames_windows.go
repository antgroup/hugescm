//go:build windows

package crosswords

import (
	"strings"
	"syscall"
	"unsafe"
)

var procGetComputerNameExW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetComputerNameExW")

const (
	computerNamePhysicalNetBIOS           = 4
	computerNamePhysicalDnsHostname       = 5
	computerNamePhysicalDnsFullyQualified = 7
)

// localHostnames returns the physical DNS hostname/FQDN/NetBIOS names (OSC 7 host check).
func localHostnames() []string {
	var names []string
	for _, kind := range []uint32{computerNamePhysicalDnsHostname, computerNamePhysicalDnsFullyQualified, computerNamePhysicalNetBIOS} {
		var buf [256]uint16
		n := uint32(len(buf))
		r1, _, _ := procGetComputerNameExW.Call(
			uintptr(kind),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&n)),
		)
		if r1 == 0 || n == 0 || n > uint32(len(buf)) {
			continue
		}
		name := syscall.UTF16ToString(buf[:n])
		if name == "" {
			continue
		}
		dup := false
		for _, old := range names {
			if strings.EqualFold(old, name) {
				dup = true
				break
			}
		}
		if !dup {
			names = append(names, name)
		}
	}
	return names
}
