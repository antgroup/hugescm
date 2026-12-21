//go:build darwin

package sysmon

// stat_darwin.go reads getrusage: CPU time, and the peak resident set
// (macOS reports bytes, where Linux reports kilobytes).

import (
	"time"

	"golang.org/x/sys/unix"
)

func read() (Stat, bool) {
	var ru unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &ru); err != nil {
		return Stat{}, false
	}
	cpu := time.Duration(ru.Utime.Sec+ru.Stime.Sec)*time.Second +
		time.Duration(ru.Utime.Usec+ru.Stime.Usec)*time.Microsecond
	return Stat{CPUTime: cpu, RSS: uint64(max(ru.Maxrss, 0))}, true
}
