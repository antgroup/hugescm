// Package sysmon reads the process's own CPU time and resident memory
// for the status bar's performance readout.
package sysmon

// sysmon.go — the reading's shape and its formatting.

import (
	"fmt"
	"time"
)

// Stat is one cumulative reading of the process.
type Stat struct {
	CPUTime time.Duration // user plus system time since the process began
	RSS     uint64        // resident bytes (macOS reports the peak)
}

// Read samples the process; false means this platform has no reading.
func Read() (Stat, bool) { return read() }

// Format renders a readout: "1.2% · 84 MiB". A negative percent is an
// unknown first reading and shows as "--".
func Format(cpuPercent float64, rss uint64) string {
	cpu := "--"
	if cpuPercent >= 0 {
		cpu = fmt.Sprintf("%.1f%%", cpuPercent)
	}
	return cpu + " · " + FormatBytes(rss)
}

// FormatBytes renders a resident size in MiB, or GiB once large.
func FormatBytes(n uint64) string {
	const mib = 1 << 20
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MiB", (n+mib/2)/mib)
}
