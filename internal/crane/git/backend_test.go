package git

// backend_test.go covers repository backends, sync and PTY sizing.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mustBranch reads Branch for tests: the unborn/detached names are
// values, so only a genuine read failure fails the test.
func mustBranch(t *testing.T, b RepoBackend) string {
	t.Helper()
	name, err := b.Branch(context.Background())
	if err != nil {
		t.Fatalf("branch: %v", err)
	}
	return name
}

// assertStagedDiscard checks Discard(path, true) on a backend: a staged
// edit loses both sides, a staged addition leaves the worktree too, and
// a staged deletion comes back from HEAD.
func assertStagedDiscard(t *testing.T, b RepoBackend, dir, base string) {
	t.Helper()
	path := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	statusHas := func(p string) bool {
		staged, unstaged, err := b.Status(context.Background())
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		for _, sec := range [][]FileEntry{staged, unstaged} {
			for _, e := range sec {
				if e.Path == p {
					return true
				}
			}
		}
		return false
	}
	// A staged edit: the worktree and the index both return to HEAD.
	if err := writeRepoFile(dir, "hello.txt", base+"staged edit\n"); err != nil {
		t.Fatalf("write staged edit: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage edit: %v", err)
	}
	if err := b.Discard(context.Background(), "hello.txt", "", true); err != nil {
		t.Fatalf("discard staged edit: %v", err)
	}
	if body, err := os.ReadFile(path("hello.txt")); err != nil || string(body) != base {
		t.Errorf("staged edit discard left %q, %v; want %q", body, err, base)
	}
	if statusHas("hello.txt") {
		t.Errorf("the staged edit survived the discard")
	}
	// A staged addition: discard deletes the worktree copy too.
	if err := writeRepoFile(dir, "added.txt", "added\n"); err != nil {
		t.Fatalf("write addition: %v", err)
	}
	if err := b.Stage(context.Background(), "added.txt"); err != nil {
		t.Fatalf("stage addition: %v", err)
	}
	if err := b.Discard(context.Background(), "added.txt", "", true); err != nil {
		t.Fatalf("discard staged addition: %v", err)
	}
	if _, err := os.Stat(path("added.txt")); !os.IsNotExist(err) {
		t.Errorf("the staged addition kept its worktree copy: %v", err)
	}
	if statusHas("added.txt") {
		t.Errorf("the staged addition survived the discard")
	}
	// A staged deletion: discard restores the HEAD copy.
	if err := os.Remove(path("hello.txt")); err != nil {
		t.Fatalf("remove tracked file: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage deletion: %v", err)
	}
	if staged, _, err := b.Status(context.Background()); err != nil || len(staged) != 1 || staged[0].Marks[0] != 'D' {
		t.Fatalf("status before the deletion discards = %+v, %v", staged, err)
	}
	if err := b.Discard(context.Background(), "hello.txt", "", true); err != nil {
		t.Fatalf("discard staged deletion: %v", err)
	}
	if body, err := os.ReadFile(path("hello.txt")); err != nil || string(body) != base {
		t.Errorf("staged deletion discard left %q, %v; want %q", body, err, base)
	}
	if statusHas("hello.txt") {
		t.Errorf("the staged deletion survived the discard")
	}
}

func writeRepoFile(dir, name, content string) error {
	return osWriteFile(dir, name, content)
}

// osWriteFile writes a file inside the repo worktree.
func osWriteFile(dir, name, content string) error {
	return writeWorktreeFile(dir+"/"+name, content)
}

// commitRowsOfBackend reads the tip history.
func commitRowsOfBackend(t *testing.T, b RepoBackend) []CommitRow {
	t.Helper()
	rows, err := b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil {
		t.Fatalf("%s: commits: %v", b.Kind(), err)
	}
	return rows
}

// changedNames is git's own word on what a range moved.
func changedNames(t *testing.T, dir, from, to string) []string {
	t.Helper()
	out := gitRun(t, dir, "diff", "--name-only", from, to)
	return strings.Split(strings.TrimSpace(out), "\n")
}

// gitRunEnv is gitRun with extra environment — the ordered commits
// below need deterministic committer dates (same-second tips made the
// recent-first assertion a coin flip).
func gitRunEnv(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
