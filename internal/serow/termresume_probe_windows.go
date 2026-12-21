//go:build windows

package serow

type resumeOwnerSnapshot struct {
	started int64
	ppid    int64
	cwd     string
}

func procCwd(int64) string                   { return "" }
func procSnapshot(int64) resumeOwnerSnapshot { return resumeOwnerSnapshot{} }
func hostElevated() bool                     { return false }
func pidAcceptable(int64) bool               { return true }
