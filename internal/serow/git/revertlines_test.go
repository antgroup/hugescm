package git

// revertlines_test.go pins line-level discard on both backends: only the
// selected delta reverts, insertions drop, deletions restore, renames
// keep their staged path, and stale/out-of-range selections are refused.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// revertFixture opens a backend on a repository with one committed file
// per test case and returns it with the worktree dir.
func revertFixture(t *testing.T, kind string, files map[string]string) (RepoBackend, string) {
	t.Helper()
	ctx := context.Background()
	var dir string
	if kind == "zeta" {
		dir = newTestRepo(t)
		t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
		t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	} else {
		dir = t.TempDir()
		gitRun(t, dir, "init", "-q", "--initial-branch=main")
		gitRun(t, dir, "config", "user.name", "Tester")
		gitRun(t, dir, "config", "user.email", "tester@example.com")
		gitRun(t, dir, "config", "commit.gpgsign", "false")
	}
	var b RepoBackend
	var err error
	if kind == "zeta" {
		b, err = OpenZetaBackend(dir)
	} else {
		b, err = OpenGitBackend(dir)
	}
	if err != nil {
		t.Fatalf("open %s: %v", kind, err)
	}
	t.Cleanup(func() { _ = b.Close() })
	for name, body := range files {
		if err := writeRepoFile(dir, name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := b.Stage(ctx, name); err != nil {
			t.Fatalf("stage %s: %v", name, err)
		}
	}
	if err := b.CommitStaged(ctx, "base"); err != nil {
		t.Fatalf("%s: base commit: %v", kind, err)
	}
	return b, dir
}

// readWorktree reads a fixture file's text.
func readWorktree(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(body)
}

func TestRevertLinesBothBackends(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			base := "l0\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\n"
			b, dir := revertFixture(t, kind, map[string]string{
				"f.txt":   base,
				"del.txt": "a\nb\nc\n",
				"mix.txt": "a\nbravo\nc\nd\ne\nf\n",
			})

			// Two hunks plus an appended line.
			edited := "l0\nL1MOD\nl2\nl3\nl4\nl5\nl6\nl7\nL8MOD\nl9\nnew tail\n"
			if err := writeRepoFile(dir, "f.txt", edited); err != nil {
				t.Fatal(err)
			}
			// Revert only the first modified line; the later hunk stays.
			if err := b.RevertLines(ctx, "f.txt", true, 1, 1); err != nil {
				t.Fatalf("revert line 1: %v", err)
			}
			if got, want := readWorktree(t, dir, "f.txt"),
				"l0\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nL8MOD\nl9\nnew tail\n"; got != want {
				t.Errorf("after reverting line 1 = %q, want %q", got, want)
			}
			// Drop the appended line (new-side line 10).
			if err := b.RevertLines(ctx, "f.txt", true, 10, 10); err != nil {
				t.Fatalf("drop appended line: %v", err)
			}
			if got, want := readWorktree(t, dir, "f.txt"),
				"l0\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nL8MOD\nl9\n"; got != want {
				t.Errorf("after dropping the append = %q, want %q", got, want)
			}
			// An old-side selection of a deleted line restores it.
			if err := writeRepoFile(dir, "del.txt", "a\nc\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.RevertLines(ctx, "del.txt", false, 1, 1); err != nil {
				t.Fatalf("restore deletion: %v", err)
			}
			if got := readWorktree(t, dir, "del.txt"); got != "a\nb\nc\n" {
				t.Errorf("restored deletion = %q, want a,b,c", got)
			}
			// A new-side range covering both a modification and an
			// insertion reverts to the whole old file.
			if err := writeRepoFile(dir, "mix.txt", "a\nBRAVO\nc\nd\ne\nF\nnew\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.RevertLines(ctx, "mix.txt", true, 1, 6); err != nil {
				t.Fatalf("revert mixed range: %v", err)
			}
			if got := readWorktree(t, dir, "mix.txt"); got != "a\nbravo\nc\nd\ne\nf\n" {
				t.Errorf("mixed range = %q, want the old file", got)
			}

			// Out-of-range selections are readable errors, not splices.
			for _, tc := range []struct {
				name       string
				newSide    bool
				start, end int
			}{
				{"new past end", true, 0, 99},
				{"old past end", false, 0, 99},
				{"negative", true, -2, 0},
			} {
				err := b.RevertLines(ctx, "f.txt", tc.newSide, tc.start, tc.end)
				if err == nil || !strings.Contains(err.Error(), "outside the file") {
					t.Errorf("%s: err = %v, want an outside-the-file error", tc.name, err)
				}
			}

			// A concurrent worktree edit between the read and the write
			// is refused with ErrFileChanged and left untouched.
			before := readWorktree(t, dir, "f.txt")
			revertBeforeWrite = func() {
				if err := writeRepoFile(dir, "f.txt", before+"raced\n"); err != nil {
					t.Errorf("race write: %v", err)
				}
			}
			err := b.RevertLines(ctx, "f.txt", true, 8, 8)
			revertBeforeWrite = nil
			if !errors.Is(err, ErrFileChanged) {
				t.Errorf("concurrent edit err = %v, want ErrFileChanged", err)
			}
			if got := readWorktree(t, dir, "f.txt"); got != before+"raced\n" {
				t.Errorf("concurrent edit was overwritten: %q", got)
			}
		})
	}
}

// TestRevertLinesRename pins the staged-rename path: discarding a worktree
// edit on the new name keeps the rename and restores the index content.
func TestRevertLinesRename(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			b, dir := revertFixture(t, kind, map[string]string{"old.txt": "alpha\nbeta\n"})
			if err := os.Rename(filepath.Join(dir, "old.txt"), filepath.Join(dir, "new.txt")); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"old.txt", "new.txt"} {
				if err := b.Stage(ctx, name); err != nil {
					t.Fatalf("%s: stage rename side %s: %v", kind, name, err)
				}
			}
			if err := writeRepoFile(dir, "new.txt", "alpha\nBETA\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.RevertLines(ctx, "new.txt", true, 1, 1); err != nil {
				t.Fatalf("%s: revert renamed file: %v", kind, err)
			}
			if got := readWorktree(t, dir, "new.txt"); got != "alpha\nbeta\n" {
				t.Errorf("%s: renamed file reverted to %q", kind, got)
			}
			if _, err := os.Stat(filepath.Join(dir, "old.txt")); !os.IsNotExist(err) {
				t.Errorf("%s: the old name came back", kind)
			}
		})
	}
}
