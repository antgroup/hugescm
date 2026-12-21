//go:build !linux && !darwin

package sysmon

// stat_other.go leaves the platforms without a reading unsupported; the
// status bar hides the item.
func read() (Stat, bool) { return Stat{}, false }
