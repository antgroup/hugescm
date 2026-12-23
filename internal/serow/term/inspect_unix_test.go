//go:build unix

package term

// inspect_unix_test.go pins the foreground member picker: the closest
// ppid chain to the group leader wins, earliest start breaks ties, and a
// dead leader falls back to the newest live non-shell.

import (
	"os/exec"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/modules/vt"
)

// BenchmarkInspectForeground measures one foreground probe on a live PTY:
// the persona beat pays this once per visible pane.
func BenchmarkInspectForeground(b *testing.B) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		b.Skip("bash not installed")
	}
	tv := New(Options{
		Spawn:      Spawn{Shell: bash, Dir: b.TempDir(), Args: []string{"-c", "set -m; /bin/sleep 30"}},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11},
		Scrollback: 100,
	})
	defer tv.Close()
	if tv.Surf == nil {
		b.Skip("no surface on this machine")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if ins := tv.Inspect(); ins.Available && !ins.Idle {
			break
		}
		if time.Now().After(deadline) {
			b.Skip("no foreground process to inspect")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = tv.Inspect()
	}
}

// TestInspectForegroundSleep: a real foreground job (its own PTY process
// group) is named from its own pid, not the shell's.
func TestInspectForegroundSleep(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	tv := New(Options{
		Spawn:      Spawn{Shell: bash, Dir: t.TempDir(), Args: []string{"-c", "set -m; /bin/sleep 30"}},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11},
		Scrollback: 100,
	})
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no surface on this machine")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		ins := tv.Inspect()
		if ins.Available && !ins.Idle && ins.ProgramName == "sleep" {
			if ins.Agent != "" {
				t.Errorf("Agent = %q, want empty for sleep", ins.Agent)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Inspect never named the foreground sleep: %+v", ins)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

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
	if got := pickForeground(100, members, shellSet(100)); got != 101 {
		t.Fatalf("pickForeground = %d, want 101 (git)", got)
	}
}

// TestPickForegroundTieEarliestStart: equal distance picks the earlier-started pipeline head.
func TestPickForegroundTieEarliestStart(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 300, Ppid: 1, Start: 10},
		{Pid: 302, Ppid: 300, Start: 30}, // cat
		{Pid: 301, Ppid: 300, Start: 20}, // git
	}
	if got := pickForeground(300, members, shellSet(300)); got != 301 {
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
	if got := pickForeground(400, members, shellSet(400)); got != 402 {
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
	if got := pickForeground(500, members, shellSet(500)); got != 502 {
		t.Fatalf("pickForeground = %d, want 502 (newest fallback)", got)
	}
}

// TestPickForegroundNoCandidate: a shell-only group yields 0 for cache invalidation.
func TestPickForegroundNoCandidate(t *testing.T) {
	members := []strengthen.GroupMember{
		{Pid: 600, Ppid: 1, Start: 10},
		{Pid: 601, Ppid: 600, Start: 20},
	}
	if got := pickForeground(600, members, shellSet(600, 601)); got != 0 {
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
