package views

// changes_test.go covers the Changes list's pure row folding: the nested
// tree, the flat form, collapse/filter behavior and the order switches.

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func treeRows() []git.FileEntry {
	return []git.FileEntry{
		{Path: "a.go", Marks: " M"},
		{Path: "src/app/b.go", Marks: "M "},
		{Path: "src/c.go", Marks: " D"},
		{Path: "src/app/deep/d.go", Marks: "??"},
	}
}

func TestChangesTreeItems(t *testing.T) {
	items := changesItems(treeRows(), "", nil, true, 0)
	var got []string
	for _, it := range items {
		switch it.kind {
		case itemDir:
			got = append(got, "dir:"+it.name)
		case itemFile:
			got = append(got, "file:"+it.file.Path)
		}
	}
	want := []string{
		"dir:(root)", "file:a.go",
		"dir:src", "dir:app", "dir:deep", "file:src/app/deep/d.go",
		"file:src/app/b.go", "file:src/c.go",
	}
	if len(got) != len(want) {
		t.Fatalf("tree rows = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %q, want %q (all %v)", i, got[i], want[i], got)
		}
	}
	// The folder counts cover their whole subtree.
	counts := map[string]int{}
	depths := map[string]int{}
	for _, it := range items {
		if it.kind == itemDir {
			counts[it.name] = it.count
			depths[it.name] = it.depth
		}
	}
	if counts["src"] != 3 || counts["app"] != 2 || counts["deep"] != 1 || counts["(root)"] != 1 {
		t.Errorf("folder counts = %v", counts)
	}
	if depths["src"] != 0 || depths["app"] != 1 || depths["deep"] != 2 {
		t.Errorf("folder depths = %v", depths)
	}
	// A collapsed folder hides its subtree but keeps its own row.
	collapsed := changesItems(treeRows(), "", map[string]bool{"src": false}, true, 0)
	for _, it := range collapsed {
		if it.kind == itemFile && (it.file.Path == "src/c.go" || it.file.Path == "src/app/b.go") {
			t.Errorf("a collapsed src still showed %s", it.file.Path)
		}
	}
	// A filter force-unfolds and keeps the ancestors.
	filtered := changesItems(treeRows(), "d.go", map[string]bool{"src": false, "src/app": false}, true, 0)
	var seen []string
	for _, it := range filtered {
		if it.kind == itemFile {
			seen = append(seen, it.file.Path)
		}
	}
	if len(seen) != 1 || seen[0] != "src/app/deep/d.go" {
		t.Errorf("the filter showed %v", seen)
	}
}

func TestChangesFlatItems(t *testing.T) {
	items := changesItems(treeRows(), "", nil, false, 0)
	var got []string
	for _, it := range items {
		if it.kind == itemFile {
			got = append(got, it.file.Path)
		}
	}
	// Flat groups: root files first, then each direct directory by path.
	want := []string{"a.go", "src/c.go", "src/app/b.go", "src/app/deep/d.go"}
	if len(got) != len(want) {
		t.Fatalf("flat rows = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("flat row %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestChangesSortModes(t *testing.T) {
	rows := []git.FileEntry{
		{Path: "src/z.go", Marks: " M"},
		{Path: "src/a.go", Marks: " D"},
		{Path: "src/m.go", Marks: "A "},
	}
	names := func(mode ChangeSort) []string {
		var out []string
		for _, it := range changesItems(rows, "", nil, true, mode) {
			if it.kind == itemFile {
				out = append(out, filepath.Base(it.file.Path))
			}
		}
		return out
	}
	if got := names(SortByName); got[0] != "a.go" || got[1] != "m.go" || got[2] != "z.go" {
		t.Errorf("name order = %v", got)
	}
	// Status order: A, D, M by first mark.
	if got := names(SortByStatus); got[0] != "m.go" || got[1] != "a.go" || got[2] != "z.go" {
		t.Errorf("status order = %v", got)
	}
}

// TestApplyChangeChoice pins the click grammar: plain replaces, Ctrl/Cmd
// toggles while keeping hidden rows, Shift ranges from the anchor.
func TestApplyChangeChoice(t *testing.T) {
	order := []string{"a.go", "b.go", "c.go", "d.go"}
	cases := []struct {
		name       string
		chosen     map[string]bool
		anchor     string
		file       string
		mods       ui.Modifiers
		want       map[string]bool
		anchorWant string
	}{
		{
			name: "plain replaces", chosen: map[string]bool{"a.go": true}, anchor: "a.go",
			file: "b.go", want: map[string]bool{"b.go": true}, anchorWant: "b.go",
		},
		{
			name: "ctrl adds", chosen: map[string]bool{"a.go": true}, anchor: "a.go",
			file: "c.go", mods: ui.Ctrl, want: map[string]bool{"a.go": true, "c.go": true}, anchorWant: "c.go",
		},
		{
			name: "ctrl removes", chosen: map[string]bool{"a.go": true, "b.go": true}, anchor: "b.go",
			file: "b.go", mods: ui.Ctrl, want: map[string]bool{"a.go": true}, anchorWant: "b.go",
		},
		{
			name: "ctrl keeps filtered rows", chosen: map[string]bool{"hidden.go": true, "a.go": true}, anchor: "a.go",
			file: "b.go", mods: ui.Ctrl, want: map[string]bool{"hidden.go": true, "a.go": true, "b.go": true}, anchorWant: "b.go",
		},
		{
			name: "shift ranges", chosen: map[string]bool{"a.go": true}, anchor: "a.go",
			file: "c.go", mods: ui.Shift, want: map[string]bool{"a.go": true, "b.go": true, "c.go": true}, anchorWant: "a.go",
		},
		{
			name: "shift backwards", chosen: map[string]bool{"d.go": true}, anchor: "d.go",
			file: "b.go", mods: ui.Shift, want: map[string]bool{"b.go": true, "c.go": true, "d.go": true}, anchorWant: "d.go",
		},
		{
			name: "shift without anchor", chosen: nil, anchor: "",
			file: "b.go", mods: ui.Shift, want: map[string]bool{"b.go": true}, anchorWant: "b.go",
		},
	}
	for _, tc := range cases {
		chosen := ui.NewSet[string]()
		for path, on := range tc.chosen {
			if on {
				chosen.Add(path)
			}
		}
		anchor := ui.NewSignal(tc.anchor)
		applyChangeChoice(ChangesParams{Chosen: chosen, Anchor: anchor}, git.FileEntry{Path: tc.file}, tc.mods, order)
		got, gotAnchor := chosen.PeekKeys(), anchor.Peek()
		if len(got) != len(tc.want) || gotAnchor != tc.anchorWant {
			t.Errorf("%s: chose %v anchor %q, want %v %q", tc.name, got, gotAnchor, tc.want, tc.anchorWant)
			continue
		}
		for path := range tc.want {
			if !chosen.PeekHas(path) {
				t.Errorf("%s: %q missing from %v", tc.name, path, got)
			}
		}
	}
}
