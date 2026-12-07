//go:build darwin

package strengthen

import (
	"os"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// TestGroupProcsForSelf requires the directed kern.proc.pgrp query; ok=false means the name or interface is wrong on this host.
func TestGroupProcsForSelf(t *testing.T) {
	pgid, err := unix.Getpgid(os.Getpid())
	if err != nil {
		t.Fatalf("Getpgid(self): %v", err)
	}
	procs, ok := groupProcsFor(pgid)
	if !ok {
		t.Fatalf("groupProcsFor(%d) ok=false: kern.proc.pgrp is unavailable, the directed query name or interface is wrong", pgid)
	}
	if !groupRowsHavePid(procs, os.Getpid()) {
		t.Fatalf("direct rows for group %d omit self pid %d", pgid, os.Getpid())
	}
	if !groupMembersHavePid(GroupMembers(pgid), os.Getpid()) {
		t.Fatalf("GroupMembers(%d) omits self pid %d", pgid, os.Getpid())
	}
}

func groupRowsHavePid(procs []groupProc, pid int) bool {
	for _, p := range procs {
		if p.pid == pid {
			return true
		}
	}
	return false
}

func groupMembersHavePid(pids []int, pid int) bool {
	return slices.Contains(pids, pid)
}
