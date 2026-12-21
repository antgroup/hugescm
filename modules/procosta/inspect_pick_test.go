//go:build unix

package procosta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/strengthen"
)

func shellSet(pids ...int) func(int) bool {
	m := make(map[int]bool, len(pids))
	for _, pid := range pids {
		m[pid] = true
	}
	return func(pid int) bool { return m[pid] }
}

// TestPickForegroundClosestToLeader: git one ppid hop from the shell beats a deeper less.
func TestPickForegroundClosestToLeader(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 100, Ppid: 1, Start: 10},   // sh, leader
		{Pid: 101, Ppid: 100, Start: 20}, // git
		{Pid: 102, Ppid: 101, Start: 30}, // less
	}
	isShell := shellSet(100)
	if got := pickForeground(100, members, isShell); got != 101 {
		t.Fatalf("pickForeground = %d, want 101 (git)", got)
	}
}

// TestPickForegroundMake: sh -> make -> cc reports make, not the compiler.
func TestPickForegroundMake(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 200, Ppid: 1, Start: 10},
		{Pid: 201, Ppid: 200, Start: 20},
		{Pid: 202, Ppid: 201, Start: 30},
	}
	isShell := shellSet(200)
	if got := pickForeground(200, members, isShell); got != 201 {
		t.Fatalf("pickForeground = %d, want 201 (make)", got)
	}
}

// TestPickForegroundTieEarliestStart: equal distance picks the earlier-started pipeline head.
func TestPickForegroundTieEarliestStart(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 300, Ppid: 1, Start: 10},
		{Pid: 302, Ppid: 300, Start: 30}, // cat
		{Pid: 301, Ppid: 300, Start: 20}, // git
	}
	isShell := shellSet(300)
	if got := pickForeground(300, members, isShell); got != 301 {
		t.Fatalf("pickForeground = %d, want 301 (earlier git)", got)
	}
}

// TestPickForegroundExcludesUnreachable: no ppid path to the leader means no candidacy.
func TestPickForegroundExcludesUnreachable(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 400, Ppid: 1, Start: 10},
		{Pid: 401, Ppid: 999, Start: 5}, // orphaned reparent, no path to 400
		{Pid: 402, Ppid: 400, Start: 100},
	}
	isShell := shellSet(400)
	if got := pickForeground(400, members, isShell); got != 402 {
		t.Fatalf("pickForeground = %d, want 402", got)
	}
}

// TestPickForegroundFallsBackNewest: no reachable member picks the newest non-shell.
func TestPickForegroundFallsBackNewest(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 500, Ppid: 1, Start: 10},
		{Pid: 501, Ppid: 998, Start: 5},
		{Pid: 502, Ppid: 999, Start: 50},
	}
	isShell := shellSet(500)
	if got := pickForeground(500, members, isShell); got != 502 {
		t.Fatalf("pickForeground = %d, want 502 (newest fallback)", got)
	}
}

// TestPickForegroundNoCandidate: a shell-only group yields 0 for cache invalidation.
func TestPickForegroundNoCandidate(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 600, Ppid: 1, Start: 10},
		{Pid: 601, Ppid: 600, Start: 20},
	}
	isShell := shellSet(600, 601)
	if got := pickForeground(600, members, isShell); got != 0 {
		t.Fatalf("pickForeground = %d, want 0", got)
	}
}

// TestNewestLiveNonShell: newest start wins, and the leader row is never reported.
func TestNewestLiveNonShell(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 700, Ppid: 1, Start: 100}, // dead leader, stale row
		{Pid: 701, Ppid: 700, Start: 10},
		{Pid: 702, Ppid: 700, Start: 30},
		{Pid: 703, Ppid: 700, Start: 20},
		{Pid: 704, Ppid: 700, Start: 90}, // shell
	}
	usable := func(pid int) bool { return pid != 700 && pid != 704 }
	if got := newestLiveNonShell(members, usable); got != 702 {
		t.Fatalf("newestLiveNonShell = %d, want 702", got)
	}
	if got := newestLiveNonShell(nil, usable); got != 0 {
		t.Fatalf("empty members = %d, want 0", got)
	}
}
