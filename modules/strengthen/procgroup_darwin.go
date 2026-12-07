//go:build darwin

package strengthen

import (
	"errors"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// directGroupQueryOff records that kern.proc.pgrp is unsupported; the full scan answers from then on.
var directGroupQueryOff atomic.Bool

// groupProcsFor reads one process group directly; ok=false means fall back to the cached full scan.
func groupProcsFor(pgid int) ([]groupProc, bool) {
	if pgid <= 0 || directGroupQueryOff.Load() {
		return nil, false
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTSUP) {
			directGroupQueryOff.Store(true)
		}
		return nil, false
	}
	return kinfoGroupProcs(procs), true
}

// scanGroupProcs is one kern.proc.all walk for the shared group cache.
func scanGroupProcs() []groupProc {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	return kinfoGroupProcs(procs)
}

// kinfoGroupProcs converts kinfo_proc rows to the shared group row shape.
func kinfoGroupProcs(procs []unix.KinfoProc) []groupProc {
	out := make([]groupProc, 0, len(procs))
	for _, k := range procs {
		out = append(out, groupProc{
			pid:    int(k.Proc.P_pid),
			ppid:   int(k.Eproc.Ppid),
			pgid:   int(k.Eproc.Pgid),
			start:  int64(k.Proc.P_starttime.Sec)*1e6 + int64(k.Proc.P_starttime.Usec),
			zombie: k.Proc.P_stat == szomb,
		})
	}
	return out
}
