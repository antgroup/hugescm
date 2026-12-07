//go:build linux

package strengthen

import (
	"fmt"
	"os"
	"strings"
)

// ProcComm returns the process's command name for the shell-agnostic pane-header
// name: /proc/<pid>/comm (kernel-truncated to 16 bytes, TRIMMED newlines). ""
// on any miss so callers fall back to OSC-title heuristics.
func ProcComm(pid int) string {
	if pid <= 0 {
		return ""
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
