package serow

// statuspaths_test.go pins the path-scoped status merge.

import (
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestStatusPathTouched(t *testing.T) {
	e := git.FileEntry{Path: "src/app/main.go", Orig: "src/old.go"}
	cases := []struct {
		paths []string
		want  bool
	}{
		{nil, false},
		{[]string{"src/app/main.go"}, true},
		{[]string{"src/old.go"}, true},
		{[]string{"src"}, true},
		{[]string{"src/app"}, true},
		{[]string{"src/app/"}, false},
		{[]string{"srcx"}, false},
		{[]string{"other"}, false},
	}
	for _, tc := range cases {
		if got := statusPathTouched(e, tc.paths); got != tc.want {
			t.Errorf("statusPathTouched(%v) = %v, want %v", tc.paths, got, tc.want)
		}
	}
}

func TestMergeStatusPathRows(t *testing.T) {
	old := []git.FileEntry{
		{Path: "a.txt", Marks: " M"},
		{Path: "src/x.go", Marks: " M"},
		{Path: "src/y.go", Marks: " M"},
		{Path: "z.txt", Marks: " M"},
		{Path: "renamed.txt", Orig: "old.txt", Marks: "R "},
	}
	fresh := []git.FileEntry{
		{Path: "src/new.go", Marks: "??"},
		{Path: "a.txt", Marks: "MM"},
	}
	got := mergeStatusPathRows(old, fresh, []string{"src", "old.txt"})
	want := []git.FileEntry{
		{Path: "a.txt", Marks: "MM"},
		{Path: "src/new.go", Marks: "??"},
		{Path: "z.txt", Marks: " M"},
	}
	if len(got) != len(want) {
		t.Fatalf("merged = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("merged[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if hasPath(got, "src/x.go") || hasPath(got, "renamed.txt") {
		t.Errorf("touched rows survived: %+v", got)
	}
	if !hasPath(got, "z.txt") {
		t.Errorf("untouched row lost: %+v", got)
	}
}

func TestMergeStatusPathRowsRenameOrigin(t *testing.T) {
	old := []git.FileEntry{
		{Path: "old.txt", Marks: " D"},
		{Path: "keep.txt", Marks: " M"},
	}
	fresh := []git.FileEntry{
		{Path: "new.txt", Orig: "old.txt", Marks: "R "},
	}
	got := mergeStatusPathRows(old, fresh, nil)
	if len(got) != 2 || got[0].Path != "keep.txt" || got[1].Path != "new.txt" {
		t.Errorf("rename merge = %+v, want keep.txt and new.txt", got)
	}
}

func TestChangeEntry(t *testing.T) {
	staged := []git.FileEntry{
		{Path: "a.txt", Marks: "M "},
		{Path: "renamed.txt", Orig: "old.txt", Marks: "R "},
	}
	unstaged := []git.FileEntry{
		{Path: "a.txt", Marks: " M"},
		{Path: "new.txt", Marks: "??"},
	}
	cases := []struct {
		path string
		want git.FileEntry
	}{
		{"a.txt", git.FileEntry{Path: "a.txt", Marks: "MM"}},
		{"renamed.txt", git.FileEntry{Path: "renamed.txt", Orig: "old.txt", Marks: "R "}},
		{"new.txt", git.FileEntry{Path: "new.txt", Marks: " ?"}},
		{"none.txt", git.FileEntry{Path: "none.txt", Marks: "  "}},
	}
	for _, tc := range cases {
		if got := changeEntry(staged, unstaged, tc.path); got != tc.want {
			t.Errorf("changeEntry(%q) = %+v, want %+v", tc.path, got, tc.want)
		}
	}
}
