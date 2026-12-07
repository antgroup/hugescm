package git

// status_paths_test.go pins the watcher's incremental read: a pathspec
// scopes the answer, and odd names stay literal.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusPathsScopesToTouchedPaths(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	st, un, err := b.StatusPaths(context.Background(), []string{"a.txt"})
	if err != nil {
		t.Fatalf("StatusPaths: %v", err)
	}
	if len(st) != 0 {
		t.Errorf("staged = %+v, want none", st)
	}
	if len(un) != 1 || un[0].Path != "a.txt" {
		t.Fatalf("unstaged = %+v, want only a.txt", un)
	}
}

func TestStatusPathsKeepsOddNamesLiteral(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	name := "weird[1].txt"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, un, err := b.StatusPaths(context.Background(), []string{name})
	if err != nil {
		t.Fatalf("StatusPaths: %v", err)
	}
	if len(un) != 1 || un[0].Path != name {
		t.Fatalf("unstaged = %+v, want the literal %q", un, name)
	}
}
