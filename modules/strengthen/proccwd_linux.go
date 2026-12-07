//go:build linux

package strengthen

import (
	"fmt"
	"os"
)

// ProcCwd returns the current working directory of process pid, read live from
// /proc/<pid>/cwd (Linux). Returns "" on any error (no such pid, the dir gone
// after exit, permission). The caller is basco itself, whose tabs it spawned,
// so the readlink is permitted (same-uid). This is the shell-agnostic "inherit
// the active tab's directory" source — it does not require the shell to emit
// any OSC the way the frontend keepalive path does.
func ProcCwd(pid int) string {
	if pid <= 0 {
		return ""
	}
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	if err != nil {
		return ""
	}
	return p
}
