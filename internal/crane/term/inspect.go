package term

// inspect.go defines the live foreground-process snapshot the window
// chrome paints: the tab tile's program persona and the pane header's
// name/directory come from here, never from the shell's OSC guesses alone.

// InspectInfo is the live foreground-process snapshot for one terminal.
type InspectInfo struct {
	ProgramName string   // best-known name (agent-aware ProgramName)
	Args        []string // foreground process argv (nil when unprobed)
	Dir         string   // foreground process cwd (live)
	Agent       string   // detected coding agent ("" = none)
	Runtime     string   // script interpreter, python3 normalized
	ProcessDir  string   // foreground cwd when it differs from the shell's
	FgPgid      int      // TIOCGPGRP on the master (0 = unavailable)
	ShellPid    int
	Idle        bool // the shell itself owns the foreground group
	Exited      bool // the shell has already exited
	Available   bool // a real process read happened (false = heuristic mode)
}
