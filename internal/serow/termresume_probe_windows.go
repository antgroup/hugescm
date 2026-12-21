//go:build windows

package serow

type resumeOwnerSnapshot struct {
	started int64
	ppid    int64
	cwd     string
}

func procAlive(int64) (bool, int64)          { return true, 0 }
func procStart(int64) int64                  { return 0 }
func procCwd(int64) string                   { return "" }
func procSnapshot(int64) resumeOwnerSnapshot { return resumeOwnerSnapshot{} }
func hostElevated() bool                     { return false }
func pidAcceptable(int64) bool               { return true }
