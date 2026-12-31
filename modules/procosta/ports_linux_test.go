//go:build linux

package procosta

import (
	"net"
	"os"
	"strconv"
	"testing"
)

func TestParseProcNetAddr(t *testing.T) {
	cases := []struct {
		raw  string
		ipv6 bool
		want string
	}{
		{"0100007F", false, "127.0.0.1"},
		{"00000000", false, "0.0.0.0"},
		{"00000000000000000000000001000000", true, "::1"},
		{"00000000000000000000000000000000", true, "::"},
	}
	for _, c := range cases {
		got, err := parseProcNetAddr(c.raw, c.ipv6)
		if err != nil || got != c.want {
			t.Fatalf("addr(%s,%v)=%q err=%v want %q", c.raw, c.ipv6, got, err, c.want)
		}
	}
	if _, err := parseProcNetAddr("zz", false); err == nil {
		t.Fatal("bad hex accepted")
	}
}

func TestParseProcNetTCP(t *testing.T) {
	data := []byte("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12345 1 0\n" +
		"   1: 0100007F:1F91 00000000:0000 01 00000000:00000000 00:00000000 00000000     0        0 12346 1 0\n" +
		"   2: 00000000000000000000000001000000:2328 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 12347 1 0\n")
	out := make(map[string]ListenPort)
	if err := parseProcNetTCP(data, false, out); err != nil {
		t.Fatal(err)
	}
	if p := out["12345"]; p.Port != 8080 || p.Address != "127.0.0.1" || p.Protocol != "tcp" {
		t.Fatalf("v4 port=%+v", p)
	}
	if _, ok := out["12346"]; ok {
		t.Fatal("non-LISTEN row was kept")
	}
	data6 := []byte("  sl  local_address rem_address   st\n" +
		"   0: 00000000000000000000000001000000:2328 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 12347 1 0\n")
	if err := parseProcNetTCP(data6, true, out); err != nil {
		t.Fatal(err)
	}
	if p := out["12347"]; p.Port != 9000 || p.Address != "::1" || p.Protocol != "tcp" {
		t.Fatalf("v6 port=%+v", p)
	}
}

func TestSessionListenPortsFindsOwnedListener(t *testing.T) {
	if _, err := os.Stat("/proc/net/tcp"); err != nil {
		t.Skip("/proc/net/tcp unavailable")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("listen: %v", err)
	}
	defer ln.Close()
	wantPort := ln.Addr().(*net.TCPAddr).Port
	s := &Session{pid: os.Getpid()}
	scan, err := s.ListenPorts()
	if err != nil {
		t.Fatalf("ListenPorts: %v", err)
	}
	for _, port := range scan.Ports {
		if port.Port == wantPort && port.Address == "127.0.0.1" && port.Pid == os.Getpid() && port.Protocol == "tcp" {
			if port.Program == "" {
				t.Fatalf("listener missing program name: %+v (pid %s)", port, strconv.Itoa(os.Getpid()))
			}
			return
		}
	}
	t.Fatalf("listener %d missing from %+v", wantPort, scan.Ports)
}
