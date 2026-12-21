package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openRoot(t *testing.T, root string) *Root {
	t.Helper()
	r, err := Open(root)
	if err != nil {
		t.Fatalf("open root: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestOpsCreate(t *testing.T) {
	root := t.TempDir()
	r := openRoot(t, root)
	if err := r.CreateFile("a.txt"); err != nil {
		t.Fatalf("create file: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(root, "a.txt")); err != nil || fi.Size() != 0 {
		t.Fatalf("the file never landed: %v", err)
	}
	if err := r.CreateFile("a.txt"); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("a second create = %v, want an exists refusal", err)
	}
	if err := r.CreateDir("docs"); err != nil {
		t.Fatalf("create dir: %v", err)
	}
	if err := r.CreateDir("docs"); err == nil {
		t.Fatal("a second mkdir was accepted")
	}
	if err := r.CreateFile("nope/a.txt"); err == nil {
		t.Fatal("a create under a missing directory was accepted")
	}
}

func TestOpsRenameMove(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "alpha\n")
	writeFile(t, root, "d/b.txt", "beta\n")
	r := openRoot(t, root)

	if err := r.Rename("a.txt", "c.txt"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); !os.IsNotExist(err) {
		t.Error("the old name survived the rename")
	}
	if err := r.Rename("c.txt", "d"); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("rename onto an existing path = %v, want refusal", err)
	}
	if err := r.Move("c.txt", "d/c.txt"); err != nil {
		t.Fatalf("move: %v", err)
	}
	if err := r.Move("d", "d/inner"); err == nil || !strings.Contains(err.Error(), "itself") {
		t.Fatalf("move into itself = %v, want refusal", err)
	}
	if err := r.Move("d/c.txt", "missing/c.txt"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("move to a missing directory = %v, want refusal", err)
	}
	if err := r.Rename("d/c.txt", "d/c.txt"); err == nil {
		t.Fatal("an unchanged rename was accepted")
	}
}

func TestOpsCopyDelete(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "d/b.txt", "beta\n")
	if err := os.Chmod(filepath.Join(root, "d/b.txt"), 0o750); err != nil {
		t.Fatal(err)
	}
	r := openRoot(t, root)

	if err := r.Copy("d", "e"); err != nil {
		t.Fatalf("copy dir: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(root, "e", "b.txt"))
	if err != nil || string(body) != "beta\n" {
		t.Fatalf("the copied file = %q, %v", body, err)
	}
	if fi, err := os.Stat(filepath.Join(root, "e", "b.txt")); err != nil || fi.Mode().Perm() != 0o750 {
		t.Errorf("the copy lost its permissions: %v %v", fi.Mode(), err)
	}
	if err := r.Copy("d", "d/e"); err == nil || !strings.Contains(err.Error(), "itself") {
		t.Fatalf("copy into itself = %v, want refusal", err)
	}
	if err := r.Copy("d", "e"); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("copy onto an existing path = %v, want refusal", err)
	}
	if err := r.Delete("e"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "e")); !os.IsNotExist(err) {
		t.Error("the deleted tree survived")
	}
	if err := r.Delete("missing"); err == nil {
		t.Fatal("deleting a missing path was accepted")
	}
}

func TestOpsFenceStaysInside(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := openRoot(t, root)
	for _, call := range []struct {
		name string
		fn   func() error
	}{
		{"create", func() error { return r.CreateFile("../outside.txt") }},
		{"rename", func() error { return r.Rename("../outside.txt", "x.txt") }},
		{"copy", func() error { return r.Copy("../outside.txt", "x.txt") }},
		{"delete", func() error { return r.Delete("../outside.txt") }},
	} {
		if err := call.fn(); err == nil {
			t.Errorf("%s escaped the root", call.name)
		}
	}
	if body, err := os.ReadFile(outside); err != nil || string(body) != "secret\n" {
		t.Errorf("the outside file changed: %q %v", body, err)
	}
}
