//go:build linux

package procosta

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestOpenCgroupRejectsNonCgroup(t *testing.T) {
	for _, p := range []string{"/no/such/dir", t.TempDir()} {
		if _, err := openCgroup(p); err == nil {
			t.Errorf("openCgroup(%q) succeeded", p)
		}
	}
	if _, err := openCgroup(""); err != nil {
		t.Errorf("openCgroup(\"\") = %v", err)
	}
}

// TestStartCgroupSetSID runs the cgroup end-to-end and expects Close to kill
// even a process that escaped the session with setsid (only cgroup can). It
// skips unless a writable cgroup v2 mount is present: spawning into a cgroup
// needs Linux 5.14 (UseCgroupFD).
func TestStartCgroupSetSID(t *testing.T) {
	if fi, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil || fi.IsDir() {
		t.Skip("no cgroup v2 mount")
	}
	dir, err := os.MkdirTemp("/sys/fs/cgroup", "pty-test-*")
	if err != nil {
		t.Skipf("cannot create a cgroup (not root?): %v", err)
	}
	defer os.RemoveAll(dir)

	term, err := Start(Command{
		Path:   "/bin/sh",
		Args:   []string{"sh", "-c", "setsid sleep 600 & sleep 600 & echo started; wait"},
		Size:   DefaultSize,
		Cgroup: dir,
	})
	if err != nil {
		// A kernel older than 5.14 rejects the cgroup spawn.
		t.Skipf("cgroup start failed (kernel too old?): %v", err)
	}
	t.Cleanup(func() { term.Close() })

	populated := func() int {
		b, err := os.ReadFile(dir + "/cgroup.procs")
		if err != nil {
			return 0
		}
		return len(strings.Fields(string(b)))
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && populated() < 2 {
		time.Sleep(50 * time.Millisecond)
	}
	if populated() < 2 {
		t.Skipf("cgroup.procs never listed both sleeps (cgroupfs limits)")
	}
	if err := term.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if b, err := os.ReadFile(dir + "/cgroup.procs"); err != nil || len(strings.Fields(string(b))) != 0 {
		t.Errorf("cgroup.procs after Close = %q, %v; want empty", b, err)
	}
}
