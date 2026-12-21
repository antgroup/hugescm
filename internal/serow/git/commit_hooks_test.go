package git

// commit_hooks_test.go covers the commit path's hook protections: the
// non-interactive environment, a stdin that cannot answer a prompt, and
// a bounded timeout that kills a hanging hook.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitCommitHookEnvironmentAndTimeout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	// The hook fails if stdin gives it a line and records the prompt
	// switch so the test can read it.
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	script := "#!/bin/sh\nif read line; then exit 9; fi\nprintf '%s' \"$GIT_TERMINAL_PROMPT\" > \"$PWD/prompt.txt\"\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "changed\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "env check"); err != nil {
		t.Fatalf("commit with hook: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "prompt.txt"))
	if err != nil {
		t.Fatalf("hook did not record the environment: %v", err)
	}
	if string(got) != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT in hook = %q, want 0", got)
	}

	// A hanging hook fails at the deadline instead of pinning the call;
	// the whole hook group dies with the context.
	if err := os.Remove(filepath.Join(dir, "prompt.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "again\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	b.commitTimeout = 200 * time.Millisecond
	start := time.Now()
	err = b.CommitStaged(ctx, "hanging hook")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("a hanging hook committed")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("timeout error = %q, want a timed-out message", err)
	}
	// A group kill returns right after the deadline; leaving the shell
	// child alive would hold the output pipe until WaitDelay (2s).
	if elapsed > 1500*time.Millisecond {
		t.Errorf("hanging hook returned after %s, want a prompt group kill", elapsed)
	}
	rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
	if err != nil || len(rows) != 1 || rows[0].Message != "env check" {
		t.Fatalf("tip after hung hook = %+v (%v)", rows, err)
	}
}
