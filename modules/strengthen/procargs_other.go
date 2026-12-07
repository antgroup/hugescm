//go:build !linux && !darwin

package strengthen

// ProcArgv returns a process's argument vector. On platforms without a live
// pid→argv reader (Windows ConPTY, the BSDs) it returns nil — the frontend
// falls back to OSC-title heuristics (docs/kosca-terminal-roadmap.md §7).
func ProcArgv(pid int) []string { return nil }
