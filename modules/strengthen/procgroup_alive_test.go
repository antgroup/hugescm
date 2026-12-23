//go:build linux || darwin

package strengthen

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// TestGroupMembersSkipsZombieLeader: a group leader that ended but is not reaped
// is a zombie, not the running program; GroupMembers must surface the live member.
func TestGroupMembersSkipsZombieLeader(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not installed")
	}
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep not installed")
	}
	cmd := exec.Command("sh", "-c", "/bin/sleep 30 & exit 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sh: %v", err)
	}
	pg := cmd.Process.Pid
	defer func() {
		_ = syscall.Kill(-pg, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for ProcAlive(pg) {
		if time.Now().After(deadline) {
			t.Fatalf("leader %d never became a zombie", pg)
		}
		time.Sleep(10 * time.Millisecond)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		members := GroupMembers(pg)
		for _, pid := range members {
			if pid == pg {
				t.Fatalf("zombie leader %d listed as a live member", pg)
			}
			if ProcComm(pid) == "sleep" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no live sleep member in group %d: %v", pg, members)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestProcAliveSelfAndGone(t *testing.T) {
	if !ProcAlive(os.Getpid()) {
		t.Fatalf("ProcAlive(self %d) = false", os.Getpid())
	}
	if ProcAlive(1 << 30) {
		t.Fatal("ProcAlive(unused pid) = true")
	}
}
