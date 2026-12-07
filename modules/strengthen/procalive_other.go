//go:build !linux && !darwin

package strengthen

// ProcAlive is best-effort where no process-state reader exists: a positive pid
// is treated as running.
func ProcAlive(pid int) bool { return pid > 0 }
