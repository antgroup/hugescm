//go:build !windows

package serow

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

type resumeOwnerSnapshot struct {
	started int64
	ppid    int64
	cwd     string
}

func procOwner(pid int64) int {
	if runtime.GOOS != "linux" || pid <= 0 {
		return -1
	}
	data, err := os.ReadFile("/proc/" + strconv.FormatInt(pid, 10) + "/status")
	if err != nil {
		return -1
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			fields := strings.Fields(rest)
			if len(fields) > 1 {
				if n, err := strconv.Atoi(fields[1]); err == nil {
					return n
				}
			}
			return -1
		}
	}
	return -1
}

func procCwd(pid int64) string {
	if runtime.GOOS != "linux" || pid <= 0 {
		return ""
	}
	s, err := os.Readlink("/proc/" + strconv.FormatInt(pid, 10) + "/cwd")
	if err != nil {
		return ""
	}
	return s
}

func procSnapshot(pid int64) resumeOwnerSnapshot {
	if runtime.GOOS != "linux" || pid <= 0 {
		return resumeOwnerSnapshot{}
	}
	var snap resumeOwnerSnapshot
	data, err := os.ReadFile("/proc/" + strconv.FormatInt(pid, 10) + "/stat")
	if err == nil && len(data) <= 64<<10 {
		s := string(data)
		if rparen := strings.LastIndexByte(s, ')'); rparen >= 0 {
			fields := strings.Fields(s[rparen+1:])
			if len(fields) >= 20 {
				snap.started, _ = strconv.ParseInt(fields[19], 10, 64)
			}
			if len(fields) >= 2 {
				snap.ppid, _ = strconv.ParseInt(fields[1], 10, 64)
			}
		}
	}
	snap.cwd = procCwd(pid)
	return snap
}

func hostElevated() bool { return os.Geteuid() == 0 }

func pidAcceptable(pid int64) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(int(pid), syscall.Signal(0)); err != nil {
		return false
	}
	if runtime.GOOS == "linux" && procOwner(pid) != os.Getuid() {
		return false
	}
	return true
}
