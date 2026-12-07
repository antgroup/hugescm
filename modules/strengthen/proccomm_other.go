//go:build !linux && !darwin

package strengthen

// ProcComm returns the process's command name for the shell-agnostic pane-header
// name. On platforms without a live pid→comm reader (Windows ConPTY, the BSDs)
// it returns "" — the frontend falls back to OSC-title heuristics (the rex
// activity model, docs/kosca-terminal-roadmap.md §7). Same single-call-site platform
// uniformity as ProcCwd.
func ProcComm(pid int) string { return "" }
