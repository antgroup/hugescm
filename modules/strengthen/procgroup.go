//go:build linux || darwin

package strengthen

import (
	"sort"
	"sync"
	"time"
)

// groupProc is one process-table row the group filter reads.
type groupProc struct {
	pid    int
	ppid   int
	pgid   int
	start  int64
	zombie bool
}

// GroupMember is one live process-group member row.
type GroupMember struct {
	Pid   int
	Ppid  int
	Start int64
}

// groupMembersTTL is under the 400ms pane beat: each beat scans once, all its panes share.
const groupMembersTTL = 250 * time.Millisecond

// groupCache holds the last process-table scan shared by every pane.
var groupCache struct {
	sync.Mutex
	at    time.Time
	procs []groupProc
}

// GroupMembers lists the LIVE pids whose process group is pgid, NEWEST FIRST.
func GroupMembers(pgid int) []int {
	ms := GroupMemberProcs(pgid)
	if len(ms) == 0 {
		return nil
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Start > ms[j].Start })
	pids := make([]int, len(ms))
	for i, m := range ms {
		pids[i] = m.Pid
	}
	return pids
}

// GroupMemberProcs lists the LIVE members of process group pgid.
func GroupMemberProcs(pgid int) []GroupMember {
	if pgid <= 0 {
		return nil
	}
	// groupProcsFor is the per-platform directed query; ok=false means the cached full scan.
	if procs, ok := groupProcsFor(pgid); ok {
		return groupMemberProcsFrom(procs, pgid)
	}
	return groupMemberProcsFrom(groupCacheProcs(), pgid)
}

// InvalidateGroupCache drops the shared scan so the next query rescans.
func InvalidateGroupCache() {
	groupCache.Lock()
	groupCache.at = time.Time{}
	groupCache.procs = nil
	groupCache.Unlock()
}

// groupMemberProcsFrom filters one scanned table to live pgid members.
func groupMemberProcsFrom(procs []groupProc, pgid int) []GroupMember {
	if pgid <= 0 {
		return nil
	}
	ms := make([]GroupMember, 0, 8)
	for _, p := range procs {
		if p.pgid == pgid && !p.zombie {
			ms = append(ms, GroupMember{Pid: p.pid, Ppid: p.ppid, Start: p.start})
		}
	}
	return ms
}

// groupCacheProcs returns the shared scan, refreshing it when the TTL lapses.
func groupCacheProcs() []groupProc {
	groupCache.Lock()
	defer groupCache.Unlock()
	if time.Since(groupCache.at) < groupMembersTTL {
		return groupCache.procs
	}
	groupCache.at = time.Now()
	groupCache.procs = scanGroupProcs()
	return groupCache.procs
}

// groupMembersFrom filters one scanned table to live pgid members, newest first.
func groupMembersFrom(procs []groupProc, pgid int) []int {
	if pgid <= 0 {
		return nil
	}
	ms := make([]groupProc, 0, 8)
	for _, p := range procs {
		if p.pgid == pgid && !p.zombie {
			ms = append(ms, p)
		}
	}
	if len(ms) == 0 {
		return nil
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].start > ms[j].start })
	pids := make([]int, len(ms))
	for i, p := range ms {
		pids[i] = p.pid
	}
	return pids
}
