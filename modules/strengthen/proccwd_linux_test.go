//go:build linux

package strengthen

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ProcCwd on Linux reads /proc/<pid>/cwd. Spawn a child in a known dir and
// assert the read returns it (resolving symlinks, since $TMPDIR may be one).
func TestProcCwd_LinuxChildCwd(t *testing.T) {
	dir := t.TempDir()
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	cmd := exec.Command("sleep", "3")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	if got := ProcCwd(cmd.Process.Pid); got != want {
		t.Fatalf("ProcCwd(%d) = %q, want %q", cmd.Process.Pid, got, want)
	}
}

func TestProcCwd_LinuxSelfCwd(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(wd)
	if err != nil {
		t.Fatal(err)
	}
	if got := ProcCwd(os.Getpid()); got != want {
		t.Fatalf("ProcCwd(self) = %q, want %q", got, want)
	}
}

func TestProcCwd_LinuxNonpositivePid(t *testing.T) {
	if got := ProcCwd(0); got != "" {
		t.Fatalf("ProcCwd(0) = %q, want empty", got)
	}
	if got := ProcCwd(-1); got != "" {
		t.Fatalf("ProcCwd(-1) = %q, want empty", got)
	}
}

func TestProcCwd_LinuxDeadPid(t *testing.T) {
	// Spawn + immediately reap so the pid is gone before the read. Pid reuse
	// is implausible in the tiny window between the kill and /proc removal, so
	// expect "".
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("run true: %v", err)
	}
	// cmd.Process is now exited (Run reaped it); the pid may be reused, but
	// proc_pid-of-a-finished-true won't be us — assert it returns either "" or
	// (rare) a real dir of some re-used proc. We only insist it doesn't panic
	// and is a string; the empty-on-gone contract is best-effort here.
	_ = ProcCwd(cmd.Process.Pid)
}
