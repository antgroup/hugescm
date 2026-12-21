//go:build unix

package procosta

// Inspect reads the PTY foreground group (TIOCGPGRP) and probes its leader/member; read-only, no Surface lock.

import (
	"github.com/antgroup/hugescm/modules/strengthen"
	"golang.org/x/sys/unix"
)

func fgPgid(ptmx any) int {
	t, ok := ptmx.(*Terminal)
	if !ok {
		return 0
	}
	pg, err := t.Pgid()
	if err != nil {
		return 0
	}
	return pg
}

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

func (s *Session) Inspect() InspectInfo {
	shellPgid := pgidOfPid(s.pid)
	s.mu.Lock()
	fg := fgPgid(s.ptmx)
	s.mu.Unlock()
	program := fg > 0 && (shellPgid == 0 || fg != shellPgid)
	pid := s.pid
	if program {
		if p := s.foregroundPid(fg); p != 0 {
			pid = p
		}
	}
	comm := strengthen.ProcComm(pid)
	argv := strengthen.ProcArgv(pid)
	if pid != s.pid && comm == "" && len(argv) == 0 {
		// the selected process may have been reaped between selection and the read
		pid = s.pid
		comm = strengthen.ProcComm(pid)
		argv = strengthen.ProcArgv(pid)
	}
	name := strengthen.ProgramName(comm, argv)
	var agent, runtimeName, processDir string
	if program && pid != s.pid {
		if a := strengthen.DetectAgent(comm, argv); a != "" {
			agent = a
			name = a
		}
		runtimeName = strengthen.RuntimeName(comm)
		if runtimeName == "" && len(argv) > 0 {
			runtimeName = strengthen.RuntimeName(argv[0])
		}
	}
	shellDir := strengthen.ProcCwd(s.pid)
	dir := shellDir
	if pid != s.pid {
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
		ShellPid:    s.pid,
		Idle:        fg == 0 || shellPgid == fg,
		Exited:      s.exitedYes(),
		Available:   true,
	}
}

func (s *Session) foregroundPid(fg int) int {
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
		return fg // a live foreground shell (nested prompt) is the report
	}
	// a dead leader leaves the newest live non-shell as the reporting process
	return newestLiveNonShell(strengthen.GroupMemberProcs(fg), func(pid int) bool {
		return pid != fg && pid != s.pid && !isShell(pid)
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
