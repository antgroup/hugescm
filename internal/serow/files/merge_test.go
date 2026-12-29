package files

// merge_test.go pins the status fold: path order, side marks, rename
// origin, duplicates and the unsorted fallback.

import (
	"slices"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestMergeChanges(t *testing.T) {
	staged := []git.FileEntry{
		{Path: "a.txt", Marks: "M "},
		{Path: "both.txt", Marks: "MM", Orig: "old.txt"},
		{Path: "gone.txt", Marks: "D "},
	}
	unstaged := []git.FileEntry{
		{Path: "both.txt", Marks: " M"},
		{Path: "new.txt", Marks: "??"},
		{Path: "z.txt", Marks: " M"},
	}
	got := MergeChanges(staged, unstaged)
	want := []git.FileEntry{
		{Path: "a.txt", Marks: "M "},
		{Path: "both.txt", Marks: "MM", Orig: "old.txt"},
		{Path: "gone.txt", Marks: "D "},
		{Path: "new.txt", Marks: " ?"},
		{Path: "z.txt", Marks: " M"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MergeChanges = %+v, want %+v", got, want)
	}
	if n := ChangedCount(staged, unstaged); n != len(want) {
		t.Errorf("ChangedCount = %d, want %d", n, len(want))
	}
	if !HasChanges(staged, nil) || HasChanges(nil, nil) {
		t.Error("HasChanges disagrees with the inputs")
	}
}

func TestMergeChangesUnsorted(t *testing.T) {
	staged := []git.FileEntry{
		{Path: "c.txt", Marks: "M "},
		{Path: "a.txt", Marks: "A "},
	}
	unstaged := []git.FileEntry{
		{Path: "b.txt", Marks: " M"},
		{Path: "a.txt", Marks: " M"},
	}
	got := MergeChanges(staged, unstaged)
	want := []git.FileEntry{
		{Path: "a.txt", Marks: "AM"},
		{Path: "b.txt", Marks: " M"},
		{Path: "c.txt", Marks: "M "},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MergeChanges(unsorted) = %+v, want %+v", got, want)
	}
	if n := ChangedCount(staged, unstaged); n != len(want) {
		t.Errorf("ChangedCount(unsorted) = %d, want %d", n, len(want))
	}
}

func TestMergeChangesDuplicates(t *testing.T) {
	staged := []git.FileEntry{
		{Path: "a.txt", Marks: "M ", Orig: "first.txt"},
		{Path: "a.txt", Marks: "A "},
	}
	got := MergeChanges(staged, nil)
	want := []git.FileEntry{{Path: "a.txt", Marks: "A ", Orig: "first.txt"}}
	if !slices.Equal(got, want) {
		t.Fatalf("MergeChanges(duplicates) = %+v, want %+v", got, want)
	}
	if n := ChangedCount(staged, nil); n != 1 {
		t.Errorf("ChangedCount(duplicates) = %d, want 1", n)
	}
}

func TestMergeChangesEmpty(t *testing.T) {
	if got := MergeChanges(nil, nil); got != nil {
		t.Fatalf("MergeChanges(nil, nil) = %+v, want nil", got)
	}
	if n := ChangedCount(nil, nil); n != 0 {
		t.Errorf("ChangedCount(nil, nil) = %d, want 0", n)
	}
}
