package procosta

type InspectInfo struct {
	ProgramName string   `json:"program,omitempty"`    // best-known name (agent-aware ProgramName)
	Args        []string `json:"args,omitempty"`       // foreground process argv (nil when unprobed)
	Dir         string   `json:"dir,omitempty"`        // foreground process cwd (live)
	Agent       string   `json:"agent,omitempty"`      // detected coding agent ("" = none)
	Runtime     string   `json:"runtime,omitempty"`    // script interpreter, python3 normalized
	ProcessDir  string   `json:"processDir,omitempty"` // foreground cwd when it differs from the shell's
	FgPgid      int      `json:"fgPgid,omitempty"`     // TIOCGPGRP on the master (0 = unavailable)
	ShellPid    int      `json:"shellPid,omitempty"`
	Idle        bool     `json:"idle"`      // fgPgid is the shell's own group (or unknown) → "at prompt"
	Exited      bool     `json:"exited"`    // the shell has already exited (Done closed)
	Available   bool     `json:"available"` // a real process read happened (false → heuristic mode)
}
