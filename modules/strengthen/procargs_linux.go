//go:build linux

package strengthen

import (
	"fmt"
	"os"
	"strings"
)

// ProcArgv returns a process's argument vector from /proc/<pid>/cmdline
// (NUL-separated). nil on any miss (callers degrade to comm-only).
func ProcArgv(pid int) []string {
	if pid <= 0 {
		return nil
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil
	}
	parts := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
	if len(parts) == 1 && parts[0] == "" {
		return nil
	}
	return parts
}
