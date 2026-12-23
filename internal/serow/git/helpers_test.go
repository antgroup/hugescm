package git

// helpers_test.go is the git package's copy of the app's test fixtures.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

func sameTestPath(a, b string) bool {
	if a == b {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		a = resolved
	}
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		b = resolved
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := zeta.Init(context.Background(), &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
		t.Fatalf("init: %v", err)
	}
	return dir
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimRight(string(out), "\n")
}

func scratchGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	for name, body := range files {
		if err := writeWorktreeFile(filepath.Join(dir, name), body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func writeWorktreeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(path), err)
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func hasPath(entries []FileEntry, path string) bool {
	for _, e := range entries {
		if e.Path == path {
			return true
		}
	}
	return false
}

func syncGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRunEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=2023-11-14T22:13:20 +0000",
		"GIT_COMMITTER_DATE=2023-11-14T22:13:20 +0000",
	}, "commit", "-q", "-m", "first")
	gitRun(t, dir, "branch", "older")
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	// The local side's one commit past the upstream.
	gitRunEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=2023-11-14T22:15:00 +0000",
		"GIT_COMMITTER_DATE=2023-11-14T22:15:00 +0000",
	}, "commit", "-q", "--allow-empty", "-m", "local one")
	// The remote side moves: a sibling clone commits and pushes, the
	// fetch brings origin/main back one commit further in.
	sibling := filepath.Join(t.TempDir(), "sibling")
	gitRun(t, dir, "clone", "-q", origin, sibling)
	gitRun(t, sibling, "config", "user.name", "Other")
	gitRun(t, sibling, "config", "user.email", "other@example.com")
	gitRun(t, sibling, "commit", "-q", "--allow-empty", "-m", "remote one")
	gitRun(t, sibling, "push", "-q", "origin", "main")
	gitRun(t, dir, "fetch", "-q", "origin")
	return dir
}
