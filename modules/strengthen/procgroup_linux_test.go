//go:build linux

package strengthen

import (
	"os"
	"syscall"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	// A real-ish stat body: 22+ fields, starttime (field 22) = 1234567,
	// pgrp (field 5) = 1400. Fields after ')' start at state (field 3).
	// Body tokens follow the real kernel layout — fields after the last ')'
	// start at state (field 3), so field N is tail index N-3: pgrp (field 5)
	// = index 2, starttime (field 22) = index 19. (The pre-fix body held one
	// token too many before starttime and had ppid/pgrp swapped, asserting an
	// off-by-one the live /proc reader never exhibits.)
	full := "1442 (bash) S 1442 1400 1400 34816 1442 4194560 1234 0 0 0 " +
		"0 0 0 0 0 0 0 0 1234567 77777 9999999 18446744073709551615"
	pid, pgrp, start, ok := parseProcStat([]byte(full))
	if !ok || pid != 1442 || pgrp != 1400 || start != 1234567 {
		t.Fatalf("full: pid=%d pgrp=%d start=%d ok=%v", pid, pgrp, start, ok)
	}
}

func TestParseProcStatCommWithSpacesAndParens(t *testing.T) {
	// comm is "(tmux: server)" — spaces and a colon; a trailing ')' faction
	// must not defeat the LastIndexByte split.
	body := "999 (tmux: server) S 1 999 999 0 -1 4194304 1 1 1 1 " +
		"1 1 1 1 1 1 1 1 42 1 1 1"
	pid, pgrp, start, ok := parseProcStat([]byte(body))
	if !ok || pid != 999 || pgrp != 999 || start != 42 {
		t.Fatalf("spaces: pid=%d pgrp=%d start=%d ok=%v", pid, pgrp, start, ok)
	}
	tricky := "777 (weird)name) S 1 777 777 0 -1 0 1 1 1 1 1 1 1 1 1 1 1 1 7 1 1 1"
	pid, pgrp, start, ok = parseProcStat([]byte(tricky))
	if !ok || pid != 777 || pgrp != 777 || start != 7 {
		t.Fatalf("tricky: pid=%d pgrp=%d start=%d ok=%v", pid, pgrp, start, ok)
	}
}

func TestParseProcStatRejects(t *testing.T) {
	for name, body := range map[string]string{
		"short":        "1 (x) S 1 1 1",
		"no-paren":     "1 2 3 4 5",
		"empty":        "",
		"leading-junk": ") 1 (x) S",
	} {
		if _, _, _, ok := parseProcStat([]byte(body)); ok {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

// TestGroupMemberProcsSelf: the real /proc scan lists self with a positive ppid.
func TestGroupMemberProcsSelf(t *testing.T) {
	pgid, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		t.Fatalf("Getpgid(self): %v", err)
	}
	var self GroupMember
	found := false
	for _, m := range GroupMemberProcs(pgid) {
		if m.Pid == os.Getpid() {
			self, found = m, true
			break
		}
	}
	if !found {
		t.Fatalf("GroupMemberProcs(%d) omits self pid %d", pgid, os.Getpid())
	}
	if self.Ppid <= 0 {
		t.Fatalf("self ppid = %d, want > 0", self.Ppid)
	}
}
