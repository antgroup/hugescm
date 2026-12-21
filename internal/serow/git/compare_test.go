package git

// compare_test.go pins the reference comparison verbs on both backends:
// status letters, line tallies, rename source paths, the worktree side
// and merge-base.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// compareFixture builds a repository with a base commit, a feature
// branch that adds, modifies, deletes and renames a file, and a main
// branch that diverged after the base. It returns the opened backend
// and the three commit hashes.
func compareFixture(t *testing.T, kind string) (RepoBackend, string, string, string) {
	t.Helper()
	ctx := context.Background()
	var dir string
	if kind == "zeta" {
		dir = newTestRepo(t)
		t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
		t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	} else {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git not installed")
		}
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

	write := func(name, body string) {
		t.Helper()
		if err := writeRepoFile(dir, name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	stage := func(name string) {
		t.Helper()
		if err := b.Stage(ctx, name); err != nil {
			t.Fatalf("stage %s: %v", name, err)
		}
	}
	head := func() string {
		t.Helper()
		rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
		if err != nil || len(rows) == 0 {
			t.Fatalf("head commit: %v, %v", rows, err)
		}
		return rows[0].Hash
	}

	write("modify.txt", "one\ntwo\n")
	write("remove.txt", "gone\n")
	write("oldname.txt", "alpha\nbravo\ncharlie\n")
	for _, name := range []string{"modify.txt", "remove.txt", "oldname.txt"} {
		stage(name)
	}
	if err := b.CommitStaged(ctx, "base"); err != nil {
		t.Fatalf("%s: base commit: %v", kind, err)
	}
	base := head()

	if err := b.CreateBranch(ctx, "feature"); err != nil {
		t.Fatalf("%s: create branch: %v", kind, err)
	}
	write("modify.txt", "one\ntwo\nthree\n")
	if err := os.Remove(filepath.Join(dir, "remove.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := os.Rename(filepath.Join(dir, "oldname.txt"), filepath.Join(dir, "newname.txt")); err != nil {
		t.Fatalf("rename: %v", err)
	}
	write("added.txt", "fresh\n")
	for _, name := range []string{"modify.txt", "remove.txt", "oldname.txt", "newname.txt", "added.txt"} {
		stage(name)
	}
	if err := b.CommitStaged(ctx, "feature"); err != nil {
		t.Fatalf("%s: feature commit: %v", kind, err)
	}
	feature := head()

	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatalf("%s: checkout main: %v", kind, err)
	}
	write("modify.txt", "main change\n")
	stage("modify.txt")
	if err := b.CommitStaged(ctx, "main"); err != nil {
		t.Fatalf("%s: main commit: %v", kind, err)
	}
	main := head()
	return b, base, feature, main
}

func findCompare(t *testing.T, files []CompareFile, path string) CompareFile {
	t.Helper()
	for _, f := range files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("compare row %q missing: %+v", path, files)
	return CompareFile{}
}

func TestCompareFilesBothBackends(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			b, base, feature, main := compareFixture(t, kind)

			files, err := b.CompareFiles(ctx, base, feature)
			if err != nil {
				t.Fatalf("compare base..feature: %v", err)
			}
			if len(files) != 4 {
				t.Fatalf("rows = %d, want 4: %+v", len(files), files)
			}
			added := findCompare(t, files, "added.txt")
			if added.Mark != "A" || added.Adds != 1 || added.Dels != 0 {
				t.Errorf("added.txt = %+v", added)
			}
			modified := findCompare(t, files, "modify.txt")
			if modified.Mark != "M" || modified.Adds != 1 || modified.Dels != 0 {
				t.Errorf("modify.txt = %+v", modified)
			}
			removed := findCompare(t, files, "remove.txt")
			if removed.Mark != "D" || removed.Dels != 1 {
				t.Errorf("remove.txt = %+v", removed)
			}
			renamed := findCompare(t, files, "newname.txt")
			if renamed.Mark != "R" || renamed.Old != "oldname.txt" {
				t.Errorf("newname.txt = %+v, want R from oldname.txt", renamed)
			}

			// The diverged main branch: modify.txt rewrote two lines and added one.
			files, err = b.CompareFiles(ctx, base, main)
			if err != nil {
				t.Fatalf("compare base..main: %v", err)
			}
			if len(files) != 1 {
				t.Fatalf("base..main rows = %d, want 1: %+v", len(files), files)
			}
			if f := files[0]; f.Path != "modify.txt" || f.Mark != "M" || f.Adds != 1 || f.Dels != 2 {
				t.Errorf("base..main modify = %+v, want M +1 -2", f)
			}

			// Head against the worktree sees the dirty tracked edit; an
			// untracked file stays out, matching `git diff <rev>`.
			if err := writeRepoFile(bRoot(b), "modify.txt", "dirty worktree\n"); err != nil {
				t.Fatalf("dirty write: %v", err)
			}
			if err := writeRepoFile(bRoot(b), "untracked.txt", "new\n"); err != nil {
				t.Fatalf("untracked write: %v", err)
			}
			wf, err := b.CompareFiles(ctx, main, "")
			if err != nil {
				t.Fatalf("compare main..worktree: %v", err)
			}
			dirty := findCompare(t, wf, "modify.txt")
			if dirty.Mark != "M" || dirty.Adds != 1 || dirty.Dels != 1 {
				t.Errorf("worktree modify = %+v, want M +1 -1", dirty)
			}
			for _, f := range wf {
				if f.Path == "untracked.txt" {
					t.Errorf("worktree compare listed untracked.txt: %+v", f)
				}
			}

			// Invalid revisions are errors, not empty lists.
			if _, err := b.CompareFiles(ctx, "no-such-rev", main); err == nil {
				t.Errorf("invalid base accepted")
			}
			if _, err := b.CompareFiles(ctx, "", main); err == nil {
				t.Errorf("empty base accepted")
			}
		})
	}
}

func TestMergeBaseBothBackends(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			b, base, feature, main := compareFixture(t, kind)
			got, err := b.MergeBase(ctx, feature, main)
			if err != nil {
				t.Fatalf("merge base: %v", err)
			}
			if got != base {
				t.Errorf("merge base = %q, want %q", got, base)
			}
			// Branch names resolve as revisions too.
			got, err = b.MergeBase(ctx, "feature", "main")
			if err != nil || got != base {
				t.Errorf("merge base by branch = %q, %v; want %q", got, err, base)
			}
			// A commit is its own ancestor.
			if got, err := b.MergeBase(ctx, feature, feature); err != nil || got != feature {
				t.Errorf("self merge base = %q, %v; want %q", got, err, feature)
			}
			if _, err := b.MergeBase(ctx, "no-such-rev", main); err == nil {
				t.Errorf("invalid revision accepted")
			}
			if _, err := b.MergeBase(ctx, "", main); err == nil {
				t.Errorf("empty revision accepted")
			}
		})
	}
}

// TestGitMergeBaseUnrelated pins the empty-history answer on git: two
// roots share no ancestor and merge-base exits 1 without stderr.
func TestGitMergeBaseUnrelated(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	gitRun(t, dir, "checkout", "-q", "--orphan", "lonely")
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "b.txt"), "b\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "root two")
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	got, err := b.MergeBase(context.Background(), "main", "lonely")
	if err != nil {
		t.Fatalf("unrelated merge base: %v", err)
	}
	if got != "" {
		t.Errorf("unrelated merge base = %q, want empty", got)
	}
}

// bRoot names the backend's worktree root for the dirty-write step.
func bRoot(b RepoBackend) string { return b.Root() }
