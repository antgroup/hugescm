//go:build darwin

package strengthen

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ProcCwd on macOS reads the child's cwd via libproc's proc_pidinfo +
// PROC_PIDVNODEPATHINFO, deriving the cdir path offset from the byte count
// (see proccwd_darwin.go). Spawn a child in a known dir and assert the read
// returns it (resolving symlinks, since $TMPDIR on macOS is under /var, one).
// This is the "lock against a real darwin build" verification gate the
// proccwd_darwin.go header asked for — it goes red on a mac if the
// size-independent offset derivation is off.
func TestProcCwd_DarwinChildCwd(t *testing.T) {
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

func TestProcCwd_DarwinSelfCwd(t *testing.T) {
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

func TestProcCwd_DarwinNonpositivePid(t *testing.T) {
	if got := ProcCwd(0); got != "" {
		t.Fatalf("ProcCwd(0) = %q, want empty", got)
	}
	if got := ProcCwd(-1); got != "" {
		t.Fatalf("ProcCwd(-1) = %q, want empty", got)
	}
}
