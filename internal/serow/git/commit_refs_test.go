package git

// commit_refs_test.go covers V3's ref-at-commit verbs on both backends:
// creating a branch at a non-HEAD commit without moving the worktree,
// creating a tag at one, detached checkout and the error paths.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// commitRefsFixture builds a two-commit repository and returns the
// backend, its worktree and both commit hashes (base..tip).
func commitRefsFixture(t *testing.T, kind string) (RepoBackend, string, string, string) {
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

	head := func() string {
		t.Helper()
		rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
		if err != nil || len(rows) == 0 {
			t.Fatalf("head: %v, %v", rows, err)
		}
		return rows[0].Hash
	}
	if err := writeRepoFile(dir, "f.txt", "base\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "f.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "base"); err != nil {
		t.Fatal(err)
	}
	base := head()
	if err := writeRepoFile(dir, "f.txt", "tip\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "f.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "tip"); err != nil {
		t.Fatal(err)
	}
	return b, dir, base, head()
}

func TestRefActionsAtCommitBothBackends(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			b, dir, base, tip := commitRefsFixture(t, kind)

			// Branch at the non-HEAD base commit: HEAD and the worktree
			// do not move.
			if err := b.CreateBranchAt(ctx, "at-base", base); err != nil {
				t.Fatalf("create branch at base: %v", err)
			}
			if got := mustBranch(t, b); got != "main" {
				t.Errorf("HEAD moved to %q, want main", got)
			}
			if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "tip\n" {
				t.Errorf("worktree moved: %q (%v)", body, err)
			}
			names, err := b.BranchList(ctx)
			if err != nil {
				t.Fatalf("branch list: %v", err)
			}
			found := false
			for _, n := range names {
				if n == "at-base" {
					found = true
				}
			}
			if !found {
				t.Errorf("at-base missing from %v", names)
			}
			// Switching to it proves the ref points at base.
			if err := b.CheckoutBranch(ctx, "at-base"); err != nil {
				t.Fatalf("checkout at-base: %v", err)
			}
			rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
			if err != nil || len(rows) != 1 || rows[0].Hash != base {
				t.Errorf("at-base tip = %+v, want %s", rows, base)
			}
			if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "base\n" {
				t.Errorf("at-base worktree = %q (%v)", body, err)
			}
			if err := b.CheckoutBranch(ctx, "main"); err != nil {
				t.Fatalf("back to main: %v", err)
			}

			// Error paths: duplicate and invalid names.
			if err := b.CreateBranchAt(ctx, "at-base", base); err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Errorf("duplicate branch err = %v, want already exists", err)
			}
			if err := b.CreateBranchAt(ctx, "bad name", base); err == nil || !strings.Contains(err.Error(), "valid branch name") {
				t.Errorf("invalid branch err = %v, want valid-name error", err)
			}

			// Tag at the base commit, then detached checkout at it and back.
			if err := b.CreateTag(ctx, "base-tag", base, ""); err != nil {
				t.Fatalf("tag at base: %v", err)
			}
			tags, err := b.Tags(ctx)
			if err != nil {
				t.Fatalf("tags: %v", err)
			}
			hasTag := false
			for _, tag := range tags {
				if tag.Name == "base-tag" {
					hasTag = true
				}
			}
			if !hasTag {
				t.Errorf("base-tag missing from %v", tags)
			}
			if err := b.CheckoutRef(ctx, "base-tag"); err != nil {
				t.Fatalf("detached checkout: %v", err)
			}
			got := mustBranch(t, b)
			if !strings.HasPrefix(got, "detached ") || !strings.Contains(got, base[:7]) {
				t.Errorf("detached branch name = %q, want detached %s", got, base[:7])
			}
			rows, err = b.Commits(ctx, CommitQuery{Limit: 1})
			if err != nil || len(rows) != 1 || rows[0].Hash != base {
				t.Errorf("detached tip = %+v, want %s", rows, base)
			}
			if err := b.CheckoutBranch(ctx, "main"); err != nil {
				t.Fatalf("back to main after detach: %v", err)
			}
			if got := mustBranch(t, b); got != "main" {
				t.Errorf("branch after returning = %q, want main", got)
			}
			rows, _ = b.Commits(ctx, CommitQuery{Limit: 1})
			if len(rows) != 1 || rows[0].Hash != tip {
				t.Errorf("tip after returning = %+v, want %s", rows, tip)
			}
		})
	}
}
