//go:build darwin

package strengthen

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// ProcComm returns the process's command name (p_comm, cut at 16 bytes by the
// kernel) for the shell-agnostic pane-header name: read from sysctl
// kern.proc.pid (kinfo_proc.Proc.P_comm). Same-uid children of basco only —
// the_session pid comes from the PTY we spawned. "" on any miss (pid gone,
// sysctl denied) so callers fall back to OSC-title heuristics.
func ProcComm(pid int) string {
	if pid <= 0 {
		return ""
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return ""
	}
	comm := k.Proc.P_comm[:]
	if i := bytes.IndexByte(comm, 0); i >= 0 {
		comm = comm[:i]
	}
	return string(comm)
}
