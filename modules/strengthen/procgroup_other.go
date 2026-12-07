//go:build !linux && !darwin

package strengthen

// GroupMember is one live process-group member row.
type GroupMember struct {
	Pid   int
	Ppid  int
	Start int64
}

// GroupMembers has no facility on this platform (no procfs, no kinfo walk wired up).
func GroupMembers(pgid int) []int { return nil }

// GroupMemberProcs has no facility on this platform.
func GroupMemberProcs(pgid int) []GroupMember { return nil }

// InvalidateGroupCache is a no-op without a shared scan.
func InvalidateGroupCache() {}
