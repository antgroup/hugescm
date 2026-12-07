//go:build windows

package term

// inspect_windows.go reads the foreground identity from the process tree:
// ConPTY has no TIOCGPGRP equivalent, so the newest child of the shell
// (preferring a coding agent) stands in for the foreground program.

import (
	"sync"
	"time"
	"unsafe"

	"github.com/antgroup/hugescm/modules/strengthen"
	"golang.org/x/sys/windows"
)

const (
	procSnapTTL     = 200 * time.Millisecond
	procSnapInitial = 64 << 10
	procSnapMax     = 16 << 20
)

// procSnapshot is one system process table read, indexed for tree walks.
type procSnapshot struct {
	at     time.Time
	ok     bool
	byPID  map[uint32]procEntry
	newest map[uint32]uint32
}

var (
	procSnapMu  sync.Mutex
	procSnap    *procSnapshot
	winProcArgs = newProcArgCache(procArgs)
)

// processSnapshot returns the process snapshot shared by all terminals (200ms TTL).
func processSnapshot() (*procSnapshot, bool) {
	procSnapMu.Lock()
	defer procSnapMu.Unlock()
	if procSnap != nil && time.Since(procSnap.at) < procSnapTTL {
		return procSnap, procSnap.ok
	}
	snap := &procSnapshot{at: time.Now()}
	procs, err := queryProcesses()
	if err == nil {
		snap.ok = true
		snap.byPID, snap.newest = indexProcs(procs)
	}
	procSnap = snap
	winProcArgs.reset()
	return snap, snap.ok
}

// invalidateProcessSnapshot forces the next processSnapshot call to rebuild.
func invalidateProcessSnapshot() {
	procSnapMu.Lock()
	procSnap = nil
	procSnapMu.Unlock()
}

// queryProcesses reads the whole process table in one NtQuerySystemInformation call.
func queryProcesses() ([]procEntry, error) {
	size := uint32(procSnapInitial)
	for {
		buf := make([]byte, size)
		var ret uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), size, &ret)
		if err == windows.STATUS_INFO_LENGTH_MISMATCH {
			if ret > size {
				size = ret
			} else if size < procSnapMax {
				size *= 2
			} else {
				return nil, err
			}
			if size > procSnapMax {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		return parseProcessList(buf), nil
	}
}

// parseProcessList walks the NextEntryOffset chain into procEntries.
func parseProcessList(buf []byte) []procEntry {
	var procs []procEntry
	frame := unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{})
	for off := uintptr(0); off+frame <= uintptr(len(buf)); {
		spi := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[off]))
		procs = append(procs, procEntry{
			pid:    uint32(spi.UniqueProcessID),
			parent: uint32(spi.InheritedFromUniqueProcessID),
			start:  spi.CreateTime,
			name:   procBaseName(spi.ImageName.String()),
		})
		if spi.NextEntryOffset == 0 {
			break
		}
		off += uintptr(spi.NextEntryOffset)
	}
	return procs
}

// procArgs returns a process's command line split as the C runtime does; nil on failure.
func procArgs(pid uint32) []string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	buf := make([]byte, 4096)
	for {
		var n uint32
		err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &n)
		if err == windows.STATUS_INFO_LENGTH_MISMATCH && int(n) > len(buf) && n < 1<<20 {
			buf = make([]byte, n)
			continue
		}
		if err != nil {
			return nil
		}
		break
	}
	line := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String()
	args, err := windows.DecomposeCommandLine(line)
	if err != nil {
		return nil
	}
	return args
}

// inspectTarget snapshots the shell's pid.
func (p *PTY) inspectTarget() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.proc == nil {
		return 0
	}
	return p.proc.Pid
}

// Inspect returns the live foreground-process snapshot from the process tree.
func (tv *TermView) Inspect() InspectInfo {
	ins := InspectInfo{Exited: tv.Exited.Load()}
	shellPid := tv.Pty.inspectTarget()
	ins.ShellPid = shellPid
	if shellPid == 0 {
		return ins
	}
	snap, ok := processSnapshot()
	if !ok {
		return ins
	}
	fg := foregroundPID(snap.byPID, snap.newest, uint32(shellPid), winProcArgs.get)
	pid := uint32(shellPid)
	if fg != 0 {
		pid = fg
	}
	comm := snap.byPID[pid].name
	var argv []string
	if needArgs(comm) {
		argv = winProcArgs.get(pid)
	}
	name := strengthen.ProgramName(comm, argv)
	var agent, runtimeName string
	if a := strengthen.DetectAgent(comm, argv); a != "" {
		agent = a
		name = a
	}
	runtimeName = strengthen.RuntimeName(comm)
	if runtimeName == "" && len(argv) > 0 {
		runtimeName = strengthen.RuntimeName(argv[0])
	}
	return InspectInfo{
		ProgramName: name,
		Args:        argv,
		Agent:       agent,
		Runtime:     runtimeName,
		FgPgid:      0,
		ShellPid:    shellPid,
		Idle:        fg == 0 || fg == uint32(shellPid),
		Exited:      ins.Exited,
		Available:   true,
	}
}
