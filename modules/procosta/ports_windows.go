//go:build windows && (amd64 || arm64)

package procosta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	afINet                   = 2
	afINet6                  = 23
	tcpTableOwnerPidListener = 3
	errorInsufficientBuffer  = 122
)

var (
	iphlpapi                = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

// getExtendedTcpTable calls iphlpapi!GetExtendedTcpTable for the listener table.
func getExtendedTcpTable(table unsafe.Pointer, size *uint32, af uint32) uint32 {
	r, _, _ := procGetExtendedTcpTable.Call(uintptr(table), uintptr(unsafe.Pointer(size)), 0, uintptr(af), uintptr(tcpTableOwnerPidListener), 0)
	return uint32(r)
}

func sessionListenPorts(shellPID int) ([]ListenPort, error) {
	snap, ok := processSnapshot()
	if !ok {
		return nil, errors.New("procosta: process snapshot unavailable")
	}
	children := make(map[int][]int)
	for _, entry := range snap.byPID {
		parent := int(entry.parent)
		if parent > 0 && parent != int(entry.pid) {
			children[parent] = append(children[parent], int(entry.pid))
		}
	}
	pids := descendantsFromChildren(shellPID, children)
	var out []ListenPort
	for _, family := range []struct {
		af   uint32
		ipv6 bool
	}{
		{uint32(afINet), false},
		{uint32(afINet6), true},
	} {
		ports, err := windowsTCPListeners(family.af, family.ipv6)
		if err != nil {
			return nil, err
		}
		for _, port := range ports {
			if !pids[port.Pid] {
				continue
			}
			if entry, ok := snap.byPID[uint32(port.Pid)]; ok {
				port.Program = entry.name
			}
			out = append(out, port)
		}
	}
	return out, nil
}

func windowsTCPListeners(af uint32, ipv6 bool) ([]ListenPort, error) {
	var size uint32
	ret := getExtendedTcpTable(nil, &size, af)
	if ret == 0 && size == 0 {
		return nil, nil
	}
	if ret != 0 && ret != errorInsufficientBuffer {
		return nil, fmt.Errorf("procosta: GetExtendedTcpTable size: %d", ret)
	}
	if size < 4 {
		return nil, nil
	}
	buf := make([]byte, size)
	ret = getExtendedTcpTable(unsafe.Pointer(&buf[0]), &size, af)
	if ret != 0 {
		return nil, fmt.Errorf("procosta: GetExtendedTcpTable: %d", ret)
	}
	n := int(binary.LittleEndian.Uint32(buf[:4]))
	const rowSizeV4 = 24
	const rowSizeV6 = 56
	rowSize := rowSizeV4
	if ipv6 {
		rowSize = rowSizeV6
	}
	maxRows := (len(buf) - 4) / rowSize
	if n > maxRows {
		n = maxRows
	}
	out := make([]ListenPort, 0, n)
	for i := 0; i < n; i++ {
		off := 4 + i*rowSize
		var address string
		var port int
		var pid int
		if ipv6 {
			address = net.IP(buf[off : off+16]).String()
			port = windowsPort(buf[off+20 : off+24])
			pid = int(binary.LittleEndian.Uint32(buf[off+52 : off+56]))
		} else {
			address = net.IPv4(buf[off+4], buf[off+5], buf[off+6], buf[off+7]).String()
			port = windowsPort(buf[off+8 : off+12])
			pid = int(binary.LittleEndian.Uint32(buf[off+20 : off+24]))
		}
		out = append(out, ListenPort{Port: port, Address: address, Protocol: "tcp", Pid: pid})
	}
	return out, nil
}

func windowsPort(raw []byte) int {
	return int(binary.BigEndian.Uint16(raw[:2]))
}
