//go:build darwin

package strengthen

import "golang.org/x/sys/unix"

// szomb is Darwin's unreaped-ended state (sys/proc.h; x/sys/unix does not export it).
const szomb = 5

// ProcAlive reports whether pid runs: kinfo_proc.P_stat is neither absent nor a zombie.
func ProcAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return false
	}
	return k.Proc.P_stat != 0 && k.Proc.P_stat != szomb
}
