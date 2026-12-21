//go:build !windows && !js

package term

// inspect_unix.go reads the PTY foreground group (TIOCGPGRP) and probes
// its live leader/member; read-only, no Surface lock.

import (
	"github.com/antgroup/hugescm/modules/strengthen"
	"golang.org/x/sys/unix"
)

// inspectTarget snapshots the foreground process group and the shell's
// pid; procosta answers both off its live terminal.
func (p *PTY) inspectTarget() (fg, shellPID int) {
	t := p.current()
	if t == nil {
		return 0, 0
	}
	shellPID = t.Pid()
	if pg, err := t.Pgid(); err == nil {
		fg = pg
	}
	return fg, shellPID
}

// pgidOfPID resolves the process group a pid belongs to; 0 = unknown.
func pgidOfPID(pid int) int {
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
func (tv *View) Inspect() InspectInfo {
	ins := InspectInfo{Exited: tv.Exited.Load()}
	fg, shellPID := tv.Pty.inspectTarget()
	if shellPID <= 0 {
		return ins
	}
	ins.ShellPID = shellPID

	shellPgid := pgidOfPID(shellPID)
	pid, program := inspectProgram(fg, shellPID, shellPgid)
	pid, comm, argv := inspectProcessInfo(pid, shellPID)
	if comm == "" && len(argv) == 0 {
		// No process reader on this platform (the BSDs); keep the beat on
		// its shell persona instead of reporting a blank identity.
		ins.Idle = true
		return ins
	}
	name, agent, runtimeName := inspectProgramName(comm, argv, program, pid, shellPID)
	dir, processDir := inspectDirs(pid, shellPID)
	return InspectInfo{
		ProgramName: name,
		Args:        argv,
		Dir:         dir,
		Agent:       agent,
		Runtime:     runtimeName,
		ProcessDir:  processDir,
		FgPgid:      fg,
		ShellPID:    shellPID,
		Idle:        fg == 0 || shellPgid == fg,
		Exited:      ins.Exited,
		Available:   true,
	}
}

// inspectProgram picks the process group member to report and whether a
// foreground program (rather than the shell) owns the terminal.
func inspectProgram(fg, shellPID, shellPgid int) (pid int, program bool) {
	program = fg > 0 && (shellPgid == 0 || fg != shellPgid)
	if !program {
		return shellPID, false
	}
	pid = shellPID
	if p := foregroundPID(fg, shellPID); p != 0 {
		pid = p
	}
	return pid, true
}

// inspectProcessInfo reads the target's comm and argv, falling back to
// the shell when the selected process was reaped between selection and
// the read.
func inspectProcessInfo(pid, shellPID int) (int, string, []string) {
	comm := strengthen.ProcComm(pid)
	argv := strengthen.ProcArgv(pid)
	if pid != shellPID && comm == "" && len(argv) == 0 {
		// The selected process was reaped between selection and the read.
		pid = shellPID
		comm = strengthen.ProcComm(pid)
		argv = strengthen.ProcArgv(pid)
	}
	return pid, comm, argv
}

// inspectProgramName resolves the display name, detected agent and
// runtime for a foreground program.
func inspectProgramName(comm string, argv []string, program bool, pid, shellPID int) (name, agent, runtimeName string) {
	name = strengthen.ProgramName(comm, argv)
	if !program || pid == shellPID {
		return name, "", ""
	}
	if a := strengthen.DetectAgent(comm, argv); a != "" {
		agent, name = a, a
	}
	runtimeName = strengthen.RuntimeName(comm)
	if runtimeName == "" && len(argv) > 0 {
		runtimeName = strengthen.RuntimeName(argv[0])
	}
	return name, agent, runtimeName
}

// inspectDirs reads the shell and program working directories.
func inspectDirs(pid, shellPID int) (dir, processDir string) {
	shellDir := strengthen.ProcCwd(shellPID)
	dir = shellDir
	if pid == shellPID {
		return dir, ""
	}
	dir = strengthen.ProcCwd(pid)
	if dir != "" && shellDir != "" && dir != shellDir {
		processDir = dir
	}
	return dir, processDir
}

// foregroundPID returns the process to report for group fg, or 0 for the shell.
func foregroundPID(fg, shellPID int) int {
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
		return pid != fg && pid != shellPID && !isShell(pid)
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
