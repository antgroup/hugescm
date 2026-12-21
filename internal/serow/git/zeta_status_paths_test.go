package git

// zeta_status_paths_test.go pins the zeta backend's incremental status
// read: the pathspec scopes both staged and unstaged rows, a directory
// covers its subtree, and an empty list falls back to the whole tree.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

func TestZetaStatusPathsScopesToTouchedPaths(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")

	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()

	for _, name := range []string{"a.txt", "b.txt", "sub/x.txt", "sub/y.txt"} {
		if err := writeWorktreeFile(filepath.Join(dir, name), name+"\n"); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := b.Stage(ctx, name); err != nil {
			t.Fatalf("stage %s: %v", name, err)
		}
	}
	if err := b.CommitAll(ctx, "initial"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Both files change, only one is asked about.
	for _, name := range []string{"a.txt", "b.txt", "sub/x.txt", "sub/y.txt"} {
		if err := writeWorktreeFile(filepath.Join(dir, name), name+" changed\n"); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	staged, unstaged, err := b.StatusPaths(ctx, []string{"a.txt"})
	if err != nil {
		t.Fatalf("StatusPaths: %v", err)
	}
	if len(staged) != 0 {
		t.Errorf("staged = %+v, want none", staged)
	}
	if len(unstaged) != 1 || unstaged[0].Path != "a.txt" {
		t.Fatalf("unstaged = %+v, want only a.txt", unstaged)
	}

	// A directory path covers its subtree, staged rows stay split.
	if err := b.Stage(ctx, "sub/x.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	staged, unstaged, err = b.StatusPaths(ctx, []string{"sub"})
	if err != nil {
		t.Fatalf("StatusPaths sub: %v", err)
	}
	if len(staged) != 1 || staged[0].Path != "sub/x.txt" {
		t.Fatalf("staged = %+v, want only sub/x.txt", staged)
	}
	if len(unstaged) != 1 || unstaged[0].Path != "sub/y.txt" {
		t.Fatalf("unstaged = %+v, want only sub/y.txt", unstaged)
	}

	// An untracked file answers as (? ?), and a clean path answers nothing.
	if err := writeWorktreeFile(filepath.Join(dir, "new.txt"), "new\n"); err != nil {
		t.Fatalf("write new: %v", err)
	}
	staged, unstaged, err = b.StatusPaths(ctx, []string{"new.txt"})
	if err != nil {
		t.Fatalf("StatusPaths new: %v", err)
	}
	if len(staged) != 0 || len(unstaged) != 1 || unstaged[0].Path != "new.txt" || unstaged[0].Marks != "??" {
		t.Fatalf("status new = %+v / %+v, want one untracked new.txt", staged, unstaged)
	}
	staged, unstaged, err = b.StatusPaths(ctx, []string{"missing.txt"})
	if err != nil {
		t.Fatalf("StatusPaths clean: %v", err)
	}
	if len(staged) != 0 || len(unstaged) != 0 {
		t.Fatalf("status clean = %+v / %+v, want none", staged, unstaged)
	}

	// The backend's empty list answers nothing (the watcher calls the
	// full read itself); the full read still sees every row.
	if st, un, err := b.StatusPaths(ctx, nil); err != nil || len(st)+len(un) != 0 {
		t.Fatalf("StatusPaths(nil) = %+v / %+v, %v, want none", st, un, err)
	}
	staged, unstaged, err = b.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(staged) != 1 || len(unstaged) != 4 {
		t.Fatalf("full status = %d staged / %d unstaged, want 1/4", len(staged), len(unstaged))
	}
}
