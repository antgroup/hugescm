package procosta

import (
	"os"
	"path/filepath"
	"testing"
)

// CwdOf reads a session's child cwd live from its pid. Because the Session is
// in-package, the test sets pid directly (no live PTY) using the test process's
// OWN pid — ProcCwd then resolves os.Getwd()/self, exercising the real
// Linux /proc reader (and on mac the libproc path; on other OS the stub).
func TestCwdOf_OwnPidAndCwd(t *testing.T) {
	m := NewManager()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(wd)
	if err != nil {
		t.Fatal(err)
	}
	m.sessions["self"] = &Session{id: "self", pid: os.Getpid(), done: make(chan struct{})}
	if got := m.CwdOf("self"); got != want {
		t.Fatalf("CwdOf(self) = %q, want %q (cwd-inherit read of own pid)", got, want)
	}
}

func TestCwdOf_ClosedSessionSkipsPid(t *testing.T) {
	// Done already closed ⇒ the shell is gone ⇒ its pid may be reused; CwdOf
	// must not read a stranger's cwd.
	m := NewManager()
	done := make(chan struct{})
	close(done)
	m.sessions["dead"] = &Session{id: "dead", pid: os.Getpid(), done: done}
	if got := m.CwdOf("dead"); got != "" {
		t.Fatalf("CwdOf(dead-but-was-our-pid) = %q, want empty (Done closed → skip)", got)
	}
}

func TestCwdOf_UnknownAndZeroPid(t *testing.T) {
	m := NewManager()
	if got := m.CwdOf("nope"); got != "" {
		t.Fatalf("CwdOf(unknown id) = %q, want empty", got)
	}
	m.sessions["zero"] = &Session{id: "zero", pid: 0, done: make(chan struct{})}
	if got := m.CwdOf("zero"); got != "" {
		t.Fatalf("CwdOf(pid==0) = %q, want empty (unspawned)", got)
	}
}
