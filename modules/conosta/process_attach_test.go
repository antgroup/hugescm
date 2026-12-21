package conosta

import "testing"

// TestAttachListSeedThenConnect: the normal order (seed before CONNECT) adopts the seed entry — count stays 1 and the granted value keys the later disconnect.
func TestAttachListSeedThenConnect(t *testing.T) {
	var l attachList
	l.seed(100)
	if l.count != 1 {
		t.Fatalf("seed: count=%d, want 1", l.count)
	}
	l.add(0x200, 100, 100) // CONNECT adopts the seed
	if l.count != 1 || l.entries[0].granted != 0x200 || l.entries[0].pid != 100 {
		t.Fatalf("adopt: %+v count=%d (want granted=0x200 pid=100)", l.entries[0], l.count)
	}
	l.removeByGranted(0x200)
	if l.count != 0 {
		t.Fatalf("disconnect by granted: count=%d, want 0", l.count)
	}
}

// TestAttachListConnectThenSeed covers a CONNECT that wins the race: a late seed must not demote the granted entry.
func TestAttachListConnectThenSeed(t *testing.T) {
	var l attachList
	l.add(0x214, 5208, 5208)
	l.seed(5208) // late seed — must be a no-op
	if l.count != 1 || l.entries[0].granted != 0x214 {
		t.Fatalf("late seed demoted the entry: %+v count=%d", l.entries[0], l.count)
	}
	l.removeByGranted(0x214)
	if l.count != 0 {
		t.Fatalf("disconnect by granted: count=%d, want 0", l.count)
	}
}

// TestAttachListReconnectDedups: a second CONNECT with the same granted value keeps one entry (corehost add_process dedup) and refreshes the pid.
func TestAttachListReconnectDedups(t *testing.T) {
	var l attachList
	l.add(0x10, 7, 7)
	l.add(0x10, 7, 7)
	if l.count != 1 {
		t.Fatalf("reconnect dedup: count=%d, want 1", l.count)
	}
}

// TestAttachListHelpers: a forked helper joins with its own CONNECT and pid; pids() reports both real pids deduped, and removing the shell's grant leaves the helper.
func TestAttachListHelpers(t *testing.T) {
	var l attachList
	l.seed(10)
	l.add(0x100, 10, 10) // shell
	l.add(0x108, 20, 10) // forked helper
	if got := l.pids(); len(got) != 2 || got[0] != 10 || got[1] != 20 {
		t.Fatalf("pids=%v, want [10 20]", got)
	}
	l.removeByGranted(0x108)
	if got := l.pids(); len(got) != 1 || got[0] != 10 {
		t.Fatalf("after helper exit pids=%v, want [10]", got)
	}
	l.removeByGranted(0x100)
	if got := l.pids(); len(got) != 0 {
		t.Fatalf("after shell exit pids=%v, want empty", got)
	}
}

// TestAttachListRemoveUnknownIsNoop: a stray disconnect must not corrupt the table.
func TestAttachListRemoveUnknownIsNoop(t *testing.T) {
	var l attachList
	l.add(0x30, 3, 3)
	l.removeByGranted(0x99)
	if l.count != 1 || l.entries[0].granted != 0x30 {
		t.Fatalf("unknown remove touched the table: %+v count=%d", l.entries[0], l.count)
	}
}

// TestAttachListGroups: GenerateConsoleCtrlEvent targets one console process group; 0 means every client.
func TestAttachListGroups(t *testing.T) {
	var l attachList
	l.seed(10)
	l.add(0x100, 10, 10)
	l.add(0x108, 20, 10) // same group, e.g. a forked helper
	l.add(0x110, 30, 30) // its own group
	if got := l.pidsInGroup(10); len(got) != 2 || got[0] != 10 || got[1] != 20 {
		t.Fatalf("group 10 = %v, want [10 20]", got)
	}
	if got := l.pidsInGroup(0); len(got) != 3 {
		t.Fatalf("group 0 = %v, want all three", got)
	}
	if !l.hasGroup(30) || l.hasGroup(40) {
		t.Fatalf("hasGroup(30)=%v hasGroup(40)=%v", l.hasGroup(30), l.hasGroup(40))
	}
}

// TestAttachListCap: beyond 64 entries new pids drop (corehost max_processes).
func TestAttachListCap(t *testing.T) {
	var l attachList
	for i := range 100 {
		l.add(uintptr(0x1000+i), uint32(i+1), uint32(i+1))
	}
	if l.count != 64 {
		t.Fatalf("cap: count=%d, want 64", l.count)
	}
}
