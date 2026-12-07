//go:build !windows && !js

package term

// inspect_unix.go reads the PTY foreground group (TIOCGPGRP) and probes
// its live leader/member; read-only, no Surface lock.

import (
	"os"

	"github.com/antgroup/hugescm/modules/strengthen"
	"golang.org/x/sys/unix"
)

// inspectTarget snapshots the master file and the shell's pid.
func (p *PTY) inspectTarget() (*os.File, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pid := 0
	if p.cmd != nil && p.cmd.Process != nil {
		pid = p.cmd.Process.Pid
	}
	return p.file, pid
}

// fgPgid reads the foreground process group off the PTY master; 0 = unknown.
func fgPgid(f *os.File) int {
	if f == nil {
		return 0
	}
	pg, err := unix.IoctlGetInt(int(f.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return 0
	}
	return pg
}

// pgidOfPid resolves the process group a pid belongs to; 0 = unknown.
func pgidOfPid(pid int) int {
	if pid <= 0 {
		return 0
	}
	pg, err := unix.Getpgid(pid)
	if err != nil {
		return 0
	}
	return pg
}

// inspectShellComms is the shell comms the member scan skips.
var inspectShellComms = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "fish": true, "dash": true,
	"nu": true, "pwsh": true, "ksh": true, "csh": true, "tcsh": true,
}

// Inspect returns the live foreground-process snapshot for the terminal.
func (tv *TermView) Inspect() InspectInfo {
	ins := InspectInfo{Exited: tv.Exited.Load()}
	master, shellPid := tv.Pty.inspectTarget()
	if shellPid <= 0 {
		return ins
	}
	ins.ShellPid = shellPid

	shellPgid := pgidOfPid(shellPid)
	fg := fgPgid(master)
	program := fg > 0 && (shellPgid == 0 || fg != shellPgid)
	pid := shellPid
	if program {
		if p := foregroundPid(fg, shellPid); p != 0 {
			pid = p
		}
	}
	comm := strengthen.ProcComm(pid)
	argv := strengthen.ProcArgv(pid)
	if pid != shellPid && comm == "" && len(argv) == 0 {
		// The selected process was reaped between selection and the read.
		pid = shellPid
		comm = strengthen.ProcComm(pid)
		argv = strengthen.ProcArgv(pid)
	}
	if comm == "" && len(argv) == 0 {
		// No process reader on this platform (the BSDs); keep the beat on
		// its shell persona instead of reporting a blank identity.
		ins.Idle = true
		return ins
	}
	name := strengthen.ProgramName(comm, argv)
	var agent, runtimeName, processDir string
	if program && pid != shellPid {
		if a := strengthen.DetectAgent(comm, argv); a != "" {
			agent = a
			name = a
		}
		runtimeName = strengthen.RuntimeName(comm)
		if runtimeName == "" && len(argv) > 0 {
			runtimeName = strengthen.RuntimeName(argv[0])
		}
	}
	shellDir := strengthen.ProcCwd(shellPid)
	dir := shellDir
	if pid != shellPid {
		dir = strengthen.ProcCwd(pid)
		if dir != "" && shellDir != "" && dir != shellDir {
			processDir = dir
		}
	}
	return InspectInfo{
		ProgramName: name,
		Args:        argv,
		Dir:         dir,
		Agent:       agent,
		Runtime:     runtimeName,
		ProcessDir:  processDir,
		FgPgid:      fg,
		ShellPid:    shellPid,
		Idle:        fg == 0 || shellPgid == fg,
		Exited:      ins.Exited,
		Available:   true,
	}
}

// foregroundPid returns the process to report for group fg, or 0 for the shell.
func foregroundPid(fg, shellPid int) int {
	if fg <= 0 {
		return 0
	}
	isShell := func(pid int) bool { return inspectShellComms[strengthen.ProcComm(pid)] }
	if strengthen.ProcAlive(fg) {
		if !isShell(fg) {
			return fg
		}
		if p := pickForeground(fg, strengthen.GroupMemberProcs(fg), isShell); p != 0 {
			return p
		}
		strengthen.InvalidateGroupCache()
		return 0
	}
	// A dead leader leaves the newest live non-shell as the reporting process.
	return newestLiveNonShell(strengthen.GroupMemberProcs(fg), func(pid int) bool {
		return pid != fg && pid != shellPid && !isShell(pid)
	})
}

// pickForeground picks among live non-shell members: closest ppid-chain to leader, then earliest start.
func pickForeground(leader int, members []strengthen.GroupMember, isShell func(pid int) bool) int {
	if leader <= 0 {
		return 0
	}
	ppid := make(map[int]int, len(members))
	for _, m := range members {
		ppid[m.Pid] = m.Ppid
	}
	best, bestDist := 0, 0
	var bestStart int64
	for _, m := range members {
		if m.Pid <= 0 || isShell(m.Pid) {
			continue
		}
		d, ok := ppidDistance(ppid, m.Pid, leader)
		if !ok {
			continue
		}
		if best == 0 || d < bestDist || (d == bestDist && m.Start < bestStart) {
			best, bestDist, bestStart = m.Pid, d, m.Start
		}
	}
	if best != 0 {
		return best
	}
	return newestLiveNonShell(members, func(pid int) bool {
		return pid != leader && !isShell(pid)
	})
}

// newestLiveNonShell returns the latest-started member accepted by usable.
func newestLiveNonShell(members []strengthen.GroupMember, usable func(pid int) bool) int {
	best, bestStart := 0, int64(0)
	for _, m := range members {
		if m.Pid <= 0 || !usable(m.Pid) {
			continue
		}
		if best == 0 || m.Start > bestStart {
			best, bestStart = m.Pid, m.Start
		}
	}
	return best
}

// ppidDistance counts the parent links from pid up to leader, capped at 16 hops.
func ppidDistance(ppid map[int]int, pid, leader int) (int, bool) {
	cur := pid
	for d := range 16 {
		if cur == leader {
			return d, true
		}
		next, ok := ppid[cur]
		if !ok || next <= 0 || next == cur {
			return 0, false
		}
		cur = next
	}
	if cur == leader {
		return 16, true
	}
	return 0, false
}
