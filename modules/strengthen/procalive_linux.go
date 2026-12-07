//go:build linux

package strengthen

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

// ProcAlive reports whether pid runs: /proc lists it and it is not a zombie.
func ProcAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := procStatState(b)
	return s != 0 && s != 'Z'
}

// procStatState returns the state letter (field 3) from a /proc/<pid>/stat body,
// 0 on a shape mismatch.
func procStatState(b []byte) byte {
	r := bytes.LastIndexByte(b, ')')
	if r < 0 {
		return 0
	}
	fields := strings.Fields(string(b[r+1:]))
	if len(fields) == 0 || fields[0] == "" {
		return 0
	}
	return fields[0][0]
}
