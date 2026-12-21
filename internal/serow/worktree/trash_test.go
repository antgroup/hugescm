//go:build linux

package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashMovesAndRecordsOriginalPath(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	root := t.TempDir()
	writeFile(t, root, "notes/gone.txt", "bye\n")

	if !TrashAvailable(root, "notes/gone.txt") {
		t.Fatal("the home trash should be available for a same-device file")
	}
	if err := Trash(root, "notes/gone.txt"); err != nil {
		t.Fatalf("trash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes", "gone.txt")); !os.IsNotExist(err) {
		t.Error("the trashed file still stands in the worktree")
	}
	trashed := filepath.Join(data, "Trash", "files", "gone.txt")
	body, err := os.ReadFile(trashed)
	if err != nil || string(body) != "bye\n" {
		t.Fatalf("the trashed content = %q, %v", body, err)
	}
	info, err := os.ReadFile(filepath.Join(data, "Trash", "info", "gone.txt.trashinfo"))
	if err != nil {
		t.Fatalf("trash info: %v", err)
	}
	abs := filepath.Join(root, "notes", "gone.txt")
	if !strings.Contains(string(info), "Path="+abs) || !strings.Contains(string(info), "[Trash Info]") {
		t.Errorf("trash info = %q, want the original path %q", info, abs)
	}
}

func TestTrashNameCollision(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	first := t.TempDir()
	second := t.TempDir()
	writeFile(t, first, "same.txt", "one\n")
	writeFile(t, second, "same.txt", "two\n")
	if err := Trash(first, "same.txt"); err != nil {
		t.Fatalf("first trash: %v", err)
	}
	if err := Trash(second, "same.txt"); err != nil {
		t.Fatalf("second trash: %v", err)
	}
	for _, name := range []string{"same.txt", "same.txt.2"} {
		if _, err := os.Stat(filepath.Join(data, "Trash", "files", name)); err != nil {
			t.Errorf("trash file %s missing: %v", name, err)
		}
	}
}

func TestTrashAvailableRefusesMissing(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if TrashAvailable(t.TempDir(), "missing.txt") {
		t.Error("a missing target claimed a trash seat")
	}
	if TrashAvailable(t.TempDir(), "../outside.txt") {
		t.Error("a path outside the repository claimed a trash seat")
	}
}
