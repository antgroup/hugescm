//go:build !windows && !unix

package procosta

// Inspect degrades to the shell pid + exit state with Available=false (no TIOCGPGRP equivalent).
func (s *Session) Inspect() InspectInfo {
	return InspectInfo{ShellPid: s.pid, Exited: s.exitedYes()}
}
