package git

// lifecycle_test.go covers V5: initializing and cloning repositories,
// the capability report the UI hides unsupported verbs with, and the
// enclosing-root probe for a subdirectory path.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLifecycleCapabilities pins the capability report: both kinds
// initialize, only git clones.
func TestLifecycleCapabilities(t *testing.T) {
	if got := Lifecycle("git"); !got.Init || !got.Clone {
		t.Fatalf("git caps = %+v, want init+clone", got)
	}
	if got := Lifecycle("zeta"); !got.Init || !got.Clone {
		t.Fatalf("zeta caps = %+v, want init+clone", got)
	}
	if got := Lifecycle("nope"); got.Init || got.Clone {
		t.Fatalf("unknown caps = %+v", got)
	}
	if got := InitKinds(); len(got) != 2 || got[0] != "git" || got[1] != "zeta" {
		t.Fatalf("InitKinds = %v", got)
	}
	if got := CloneKinds(); len(got) != 2 || got[0] != "git" || got[1] != "zeta" {
		t.Fatalf("CloneKinds = %v", got)
	}
}

// TestInitRepositoryBothKinds creates each kind in a fresh folder and
// opens it as an unborn repository.
func TestInitRepositoryBothKinds(t *testing.T) {
	ctx := context.Background()
	for _, kind := range InitKinds() {
		t.Run(kind, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "fresh")
			if err := InitRepository(ctx, kind, dir); err != nil {
				t.Fatalf("init %s: %v", kind, err)
			}
			b, err := OpenBackend(dir)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer b.Close()
			if b.Kind() != kind {
				t.Errorf("kind = %q, want %q", b.Kind(), kind)
			}
			if got := mustBranch(t, b); got != "unborn HEAD" {
				t.Errorf("branch = %q, want unborn HEAD", got)
			}
			staged, unstaged, err := b.Status(ctx)
			if err != nil {
				t.Fatalf("status: %v", err)
			}
			if len(staged) != 0 || len(unstaged) != 0 {
				t.Errorf("fresh status = %v / %v", staged, unstaged)
			}
			// A second init on the same folder refuses.
			if err := InitRepository(ctx, kind, dir); err == nil ||
				!strings.Contains(err.Error(), "already exists") {
				t.Errorf("second init = %v, want already exists", err)
			}
		})
	}

	// Input errors stay readable.
	ctx2 := context.Background()
	if err := InitRepository(ctx2, "git", "  "); err == nil {
		t.Error("empty folder accepted")
	}
	if err := InitRepository(ctx2, "nope", t.TempDir()); err == nil {
		t.Error("unknown kind accepted")
	}
	file := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitRepository(ctx2, "git", file); err == nil {
		t.Error("file path accepted as repository folder")
	}
}

// TestCloneRepositoryGit clones a local bare remote and opens it.
func TestCloneRepositoryGit(t *testing.T) {
	src := syncGitRepo(t)
	origin := gitRun(t, src, "remote", "get-url", "origin")
	ctx := context.Background()
	dest := filepath.Join(t.TempDir(), "cloned")
	if err := CloneRepository(ctx, "git", origin, dest); err != nil {
		t.Fatalf("clone: %v", err)
	}
	b, err := OpenBackend(dest)
	if err != nil {
		t.Fatalf("open cloned: %v", err)
	}
	defer b.Close()
	if b.Kind() != "git" || !sameTestPath(b.Root(), dest) {
		t.Fatalf("cloned backend = %s %q", b.Kind(), b.Root())
	}
	if got := mustBranch(t, b); got != "main" {
		t.Errorf("branch = %q, want main", got)
	}
	rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
	if err != nil || len(rows) != 1 {
		t.Fatalf("commits = %+v (%v)", rows, err)
	}

	// Zeta refuses a git local path as a zeta endpoint; input errors stay.
	if err := CloneRepository(ctx, "zeta", origin, filepath.Join(t.TempDir(), "z")); err == nil {
		t.Error("zeta clone of a git path succeeded")
	}
	if err := CloneRepository(ctx, "git", " ", dest+"2"); err == nil {
		t.Error("empty URL accepted")
	}
	if err := CloneRepository(ctx, "git", origin, " "); err == nil {
		t.Error("empty destination accepted")
	}
	nonEmpty := filepath.Join(t.TempDir(), "busy")
	if err := os.MkdirAll(nonEmpty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nonEmpty, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CloneRepository(ctx, "git", origin, nonEmpty); err == nil ||
		!strings.Contains(err.Error(), "not empty") {
		t.Errorf("non-empty destination = %v, want not empty", err)
	}
	if err := CloneRepository(ctx, "git", filepath.Join(t.TempDir(), "missing.git"), filepath.Join(t.TempDir(), "c")); err == nil {
		t.Error("missing remote cloned")
	}
}

// TestOpenBackendFindsEnclosingRoot keeps the existing nearest-root
// model: a subdirectory path opens the repository around it on both
// backends.
func TestOpenBackendFindsEnclosingRoot(t *testing.T) {
	ctx := context.Background()
	for _, kind := range InitKinds() {
		t.Run(kind, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "repo")
			if err := InitRepository(ctx, kind, root); err != nil {
				t.Fatalf("init: %v", err)
			}
			sub := filepath.Join(root, "a", "b")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			b, err := OpenBackend(sub)
			if err != nil {
				t.Fatalf("open subdir: %v", err)
			}
			defer b.Close()
			if !sameTestPath(b.Root(), root) {
				t.Errorf("root = %q, want %q", b.Root(), root)
			}
		})
	}
}
