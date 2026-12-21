package procosta

import (
	"golang.org/x/sys/unix"
)

// procPPIDs snapshots pid → ppid for every live process with one read of kern.proc.all.
func procPPIDs() (map[int]int, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	m := make(map[int]int, len(procs))
	for i := range procs {
		pid := int(procs[i].Proc.P_pid)
		ppid := int(procs[i].Eproc.Ppid)
		if pid <= 1 {
			continue
		}
		m[pid] = ppid
	}
	return m, nil
}

// killEdge kills one descendant only if the pid is still parent's child when the kill lands.
func killEdge(pid, parent int) error {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(kp.Proc.P_pid) != pid || kp.Eproc.Ppid != int32(parent) {
		return nil
	}
	if err := unix.Kill(pid, unix.SIGKILL); err != nil && err != unix.ESRCH {
		return err
	}
	return nil
}
