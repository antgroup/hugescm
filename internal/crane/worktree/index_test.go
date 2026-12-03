package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func names(rows []Entry) []string {
	out := make([]string, len(rows))
	for i, e := range rows {
		out[i] = e.Name
	}
	return out
}

func TestBuildIndexWorktreeSemantics(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "keep.go", "package keep\n")
	writeFile(t, root, "untracked.txt", "new\n")
	writeFile(t, root, "notes/todo.md", "# todo\n")
	writeFile(t, root, "build/out.o", "binary\n")
	writeFile(t, root, "secret/x.txt", "hidden\n")
	writeFile(t, root, "excluded.txt", "hidden\n")
	writeFile(t, root, "sub/a.log", "ignored\n")
	writeFile(t, root, "sub/b.txt", "kept\n")
	writeFile(t, root, "sub/.gitignore", "*.log\n")
	writeFile(t, root, ".gitignore", "build/\n*.tmp\n")
	writeFile(t, root, ".zetaignore", "secret/\n")
	writeFile(t, root, ".zeta/info/exclude", "excluded.txt\n")
	writeFile(t, root, ".git/config", "[core]\n")
	writeFile(t, root, ".zeta/head", "ref\n")
	if err := os.MkdirAll(filepath.Join(root, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}

	ix, err := Build(root)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	rootRows, ok := ix.Entries("")
	if !ok {
		t.Fatal("the root listing never landed")
	}
	got := names(rootRows)
	want := []string{"emptydir", "notes", "sub", ".gitignore", ".zetaignore", "keep.go", "untracked.txt"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("root = %v, want %v", got, want)
	}
	for _, hidden := range []string{".git", ".zeta", "build", "secret", "excluded.txt"} {
		for _, n := range got {
			if n == hidden {
				t.Errorf("%s leaked into the root listing", hidden)
			}
		}
	}
	if rows, ok := ix.Entries("sub"); !ok || strings.Join(names(rows), ",") != ".gitignore,b.txt" {
		t.Errorf("sub = %v (loaded %v), want the nested ignore applied", names(rows), ok)
	}
	if rows, ok := ix.Entries("emptydir"); !ok || len(rows) != 0 {
		t.Errorf("an empty directory must stay visible: %v (loaded %v)", names(rows), ok)
	}
	if ix.IsDir("notes") != true || ix.IsDir("keep.go") != false {
		t.Errorf("IsDir is wrong: dirs %v", ix.IsDir("notes"))
	}
	if !ix.Has("notes/todo.md") || !ix.Has("notes") || ix.Has("build") {
		t.Errorf("Has is wrong: todo %v, notes %v, build %v",
			ix.Has("notes/todo.md"), ix.Has("notes"), ix.Has("build"))
	}
	if _, ok := ix.Entries("missing"); ok {
		t.Error("an unvisited directory claimed a listing")
	}
}

func TestBuildUnbornHeadStillSeesFiles(t *testing.T) {
	// The index reads the disk, not HEAD: an empty repository directory
	// with files but no commits still lists them.
	root := t.TempDir()
	writeFile(t, root, "a.go", "package a\n")
	ix, err := Build(root)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	rows, ok := ix.Entries("")
	if !ok || len(rows) != 1 || rows[0].Name != "a.go" {
		t.Fatalf("root = %v (loaded %v)", names(rows), ok)
	}
}

func TestRel(t *testing.T) {
	ok := []string{"a.go", "src/a.go", "dir with space/x.txt"}
	for _, p := range ok {
		if got, err := Rel(p); err != nil || got != p {
			t.Errorf("Rel(%q) = %q, %v", p, got, err)
		}
	}
	bad := []string{"", "  ", "/abs", "../up", "a/../b", "a/.git/b", ".zeta/x", "a//b", "./a"}
	for _, p := range bad {
		if _, err := Rel(p); err == nil {
			t.Errorf("Rel(%q) accepted a bad path", p)
		}
	}
}
