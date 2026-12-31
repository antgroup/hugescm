//go:build unix

package procosta

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func inspectUntil(t *testing.T, m *Manager, id string, ok func(InspectInfo) bool) InspectInfo {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		ins := m.InspectOf(id)
		if ok(ins) {
			return ins
		}
		if time.Now().After(deadline) {
			t.Fatalf("Inspect never matched: %+v", ins)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestInspectForegroundProgram: a real foreground job (its own PTY process group)
// is named from its own pid, not the shell's. The test binary's helper mode is the job.
func TestInspectForegroundProgram(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	exe := helperExe(t)
	wantName := filepath.Base(exe)
	env := helperVars("hold", "PROCOSTA_TEST_EXE="+exe)
	m := NewManager()
	s, err := m.Start(context.Background(), bash, "", []string{"-c", `set -m; "$PROCOSTA_TEST_EXE" -test.run=^$`}, env, 80, 24)
	if err != nil {
		t.Skipf("start pty: %v", err)
	}
	t.Cleanup(func() { m.Remove(s.ID()) })

	ins := inspectUntil(t, m, s.ID(), func(ins InspectInfo) bool {
		return ins.Available && !ins.Idle && ins.ProgramName == wantName
	})
	if !ins.Available {
		t.Fatal("Inspect reported Available=false on a live PTY")
	}
	if ins.Agent != "" {
		t.Fatalf("Agent = %q, want empty for %s", ins.Agent, wantName)
	}
	if ins.Runtime != "" {
		t.Fatalf("Runtime = %q, want empty for %s", ins.Runtime, wantName)
	}
	if ins.ProcessDir != "" {
		t.Fatalf("ProcessDir = %q, want empty (same dir as the shell)", ins.ProcessDir)
	}
}

// TestInspectProcessDir: the foreground program's cwd is reported only when it
// differs from the shell's.
func TestInspectProcessDir(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	shellDir := t.TempDir()
	procDir := t.TempDir()
	want, err := filepath.EvalSymlinks(procDir)
	if err != nil {
		t.Fatal(err)
	}
	exe := helperExe(t)
	env := helperVars("hold", "PROCOSTA_TEST_EXE="+exe, "PROCOSTA_TEST_HELPER_DIR="+procDir)
	m := NewManager()
	s, err := m.Start(context.Background(), bash, shellDir, []string{"-c", `set -m; "$PROCOSTA_TEST_EXE" -test.run=^$`}, env, 80, 24)
	if err != nil {
		t.Skipf("start pty: %v", err)
	}
	t.Cleanup(func() { m.Remove(s.ID()) })

	// The helper resolves its foreground identity at exec and then chdirs: wait for the directory to land too.
	ins := inspectUntil(t, m, s.ID(), func(ins InspectInfo) bool {
		return ins.Available && !ins.Idle && ins.ProgramName == filepath.Base(exe) && ins.ProcessDir == want
	})
	if ins.ProcessDir != want {
		t.Fatalf("ProcessDir = %q, want %q (shell cwd %q)", ins.ProcessDir, want, shellDir)
	}
}
