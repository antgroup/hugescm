//go:build !linux && !darwin

package strengthen

// ProcCwd returns the current working directory of process pid. On platforms
// without a live pid→cwd reader (Windows, the BSDs, anything else) it returns
// "" — the frontend OSC parser (responders.js extractCwd) handles Windows
// shell-integration cwd; everywhere else the backend's root [cwd] policy falls
// back to $HOME. This stub keeps the single `strengthen.ProcCwd` call site
// platform-uniform (no build tags at the caller).
func ProcCwd(pid int) string { return "" }
