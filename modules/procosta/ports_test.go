package procosta

import (
	"testing"
)

func TestDescendantsFromPPID(t *testing.T) {
	ppid := map[int]int{1: 0, 10: 1, 11: 10, 12: 11, 20: 1, 21: 20}
	got := descendantsFromPPID(10, ppid)
	for _, pid := range []int{10, 11, 12} {
		if !got[pid] {
			t.Fatalf("missing descendant %d in %v", pid, got)
		}
	}
	if got[20] || got[21] || got[1] {
		t.Fatalf("unexpected pids in %v", got)
	}
}

func TestNormalizePortsSortsDedupesAndCaps(t *testing.T) {
	ports := []ListenPort{
		{Port: 8080, Address: "127.0.0.1", Pid: 2},
		{Port: 3000, Address: "0.0.0.0", Pid: 1},
		{Port: 8080, Address: "127.0.0.1", Pid: 2},
		{Port: 0, Address: "127.0.0.1", Pid: 2},
	}
	scan := normalizePorts(ports)
	if scan.Truncated || len(scan.Ports) != 2 {
		t.Fatalf("scan=%+v", scan)
	}
	if scan.Ports[0].Port != 3000 || scan.Ports[1].Port != 8080 || scan.Ports[0].Protocol != "tcp" {
		t.Fatalf("order=%+v", scan.Ports)
	}
	big := make([]ListenPort, MaxListenPorts+10)
	for i := range big {
		big[i] = ListenPort{Port: 1000 + i, Address: "127.0.0.1", Pid: 1, Protocol: "tcp"}
	}
	capped := normalizePorts(big)
	if !capped.Truncated || len(capped.Ports) != MaxListenPorts {
		t.Fatalf("capped len=%d truncated=%v", len(capped.Ports), capped.Truncated)
	}
}
