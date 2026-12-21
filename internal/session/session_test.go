package session

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func testOptions() Options {
	return Options{
		KnownViews:     []string{"changes", "history"},
		DefaultView:    "changes",
		DefaultSidebar: 280,
		MinSidebar:     MinSidebar,
		MaxSidebar:     MaxSidebar,
		TermMin:        120,
	}
}

// TestClampRestoreFields pins the P1 additions: version, sorted and
// bounded open dirs, non-negative scrolls and carets.
func TestClampRestoreFields(t *testing.T) {
	d := Clamp(Data{Tabs: []TabRecord{{
		Path:          "/repo",
		ChangesOpen:   []string{"src", "", "cmd", "src"},
		FilesOpen:     []string{"docs"},
		ChangesScroll: -3, FilesScroll: -1, HistoryScroll: -8,
		GraphScroll: -2, StashesScroll: -9,
		OpenFiles: []OpenFile{{
			Kind: "code", Path: "a.go",
			CursorLine: -1, CursorCol: -2, ScrollY: -4,
		}},
	}}}, testOptions())
	if d.Version != Version {
		t.Errorf("version = %d, want %d", d.Version, Version)
	}
	rec := d.Tabs[0]
	if want := []string{"cmd", "src"}; !reflect.DeepEqual(rec.ChangesOpen, want) {
		t.Errorf("changesOpen = %v, want %v", rec.ChangesOpen, want)
	}
	if want := []string{"docs"}; !reflect.DeepEqual(rec.FilesOpen, want) {
		t.Errorf("filesOpen = %v, want %v", rec.FilesOpen, want)
	}
	if rec.ChangesScroll != 0 || rec.FilesScroll != 0 || rec.HistoryScroll != 0 ||
		rec.GraphScroll != 0 || rec.StashesScroll != 0 {
		t.Errorf("negative scrolls = %v/%v/%v/%v/%v",
			rec.ChangesScroll, rec.FilesScroll, rec.HistoryScroll,
			rec.GraphScroll, rec.StashesScroll)
	}
	of := rec.OpenFiles[0]
	if of.CursorLine != 0 || of.CursorCol != 0 || of.ScrollY != 0 {
		t.Errorf("negative caret = %d/%d/%v", of.CursorLine, of.CursorCol, of.ScrollY)
	}
}

// TestClampOpenDirCap bounds the expanded set and keeps deterministic
// order.
func TestClampOpenDirCap(t *testing.T) {
	dirs := make([]string, 0, MaxOpenDirs+10)
	for i := MaxOpenDirs + 9; i >= 0; i-- {
		dirs = append(dirs, fmt.Sprintf("d%03d", i))
	}
	d := Clamp(Data{Tabs: []TabRecord{{Path: "/repo", FilesOpen: dirs}}}, testOptions())
	got := d.Tabs[0].FilesOpen
	if len(got) != MaxOpenDirs {
		t.Fatalf("open dirs = %d, want %d", len(got), MaxOpenDirs)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] >= got[i] {
			t.Fatalf("open dirs are not sorted at %d: %q then %q", i, got[i-1], got[i])
		}
	}
}

// TestClampKeepsKnownVersion leaves a newer file's version alone; the
// writer stamps the current one.
func TestClampKeepsKnownVersion(t *testing.T) {
	if got := Clamp(Data{Version: 7}, testOptions()).Version; got != 7 {
		t.Errorf("version = %d, want 7", got)
	}
}

// TestClampHistoryFilter trims the search field and bounds it by runes.
func TestClampHistoryFilter(t *testing.T) {
	long := strings.Repeat("界", MaxHistoryFilter+5)
	d := Clamp(Data{Tabs: []TabRecord{{Path: "/repo", HistoryFilter: "  " + long + "  "}}}, testOptions())
	got := d.Tabs[0].HistoryFilter
	if !utf8.ValidString(got) || len([]rune(got)) != MaxHistoryFilter {
		t.Fatalf("clamped filter = %d runes (valid %v), want %d", len([]rune(got)), utf8.ValidString(got), MaxHistoryFilter)
	}
	d = Clamp(Data{Tabs: []TabRecord{{Path: "/repo", HistoryFilter: "  needle  "}}}, testOptions())
	if got := d.Tabs[0].HistoryFilter; got != "needle" {
		t.Errorf("trimmed filter = %q, want needle", got)
	}
}

// TestClampKeepsGroupFields pins the group review tab's persisted
// identity through the clamp's open-file rebuild.
func TestClampKeepsGroupFields(t *testing.T) {
	d := Clamp(Data{
		Tabs: []TabRecord{{
			Path:        "/repo",
			ChangesSort: 9,
			OpenFiles: []OpenFile{
				{Kind: "diff", Path: "W:a.go", Group: true, GroupPrefix: "src"},
				{Kind: "code", Path: "/usr/local/go/src/fmt/print.go", External: true},
			},
		}},
		SearchHistory: []string{"needle", " needle ", "", "alpha", "needle"},
	}, testOptions())
	rec := d.Tabs[0]
	if rec.ChangesSort != 0 {
		t.Errorf("changes sort = %d, want the clamp's 0", rec.ChangesSort)
	}
	if len(rec.OpenFiles) != 2 {
		t.Fatalf("open files = %d", len(rec.OpenFiles))
	}
	if got := rec.OpenFiles[0]; !got.Group || got.GroupPrefix != "src" || got.Path != "W:a.go" {
		t.Errorf("group tab = %+v", got)
	}
	if !rec.OpenFiles[1].External {
		t.Errorf("the external flag was dropped")
	}
	want := []string{"needle", "alpha"}
	if len(d.SearchHistory) != len(want) {
		t.Fatalf("search history = %v", d.SearchHistory)
	}
	for i := range want {
		if d.SearchHistory[i] != want[i] {
			t.Errorf("search history = %v, want %v", d.SearchHistory, want)
		}
	}
}

// TestClampDrafts keeps hot-exit text only where it can be restored.
func TestClampDrafts(t *testing.T) {
	draft := func(s string) *string { return &s }
	fits := "one\ntwo\n"
	big := strings.Repeat("x", MaxDraftBytes+1)
	c := Clamp(Data{Tabs: []TabRecord{{
		Path: "/repo",
		OpenFiles: []OpenFile{
			{Kind: "code", Path: "a.go", Draft: draft(fits), DraftBase: "base-a"},
			{Kind: "preview", Path: "b.md", Draft: draft(fits)},
			{Kind: "code", Path: "c.go", Draft: draft(big)},
		},
		FilesSel:       "d.go",
		FilesDraft:     draft(fits),
		FilesDraftBase: "base-d",
	}}}, Options{DefaultView: "Changes", DefaultSidebar: 280, MinSidebar: 240, MaxSidebar: 360})
	rec := c.Tabs[0]
	if len(rec.OpenFiles) != 3 {
		t.Fatalf("open files = %d", len(rec.OpenFiles))
	}
	if got := rec.OpenFiles[0]; got.Draft == nil || *got.Draft != fits || got.DraftBase != "base-a" {
		t.Errorf("code draft = %+v", got)
	}
	if rec.OpenFiles[1].Draft != nil || rec.OpenFiles[1].DraftBase != "" {
		t.Errorf("preview kept a draft: %+v", rec.OpenFiles[1])
	}
	if rec.OpenFiles[2].Draft != nil || rec.OpenFiles[2].DraftBase != "" {
		t.Errorf("oversized draft survived: %d bytes", len(*rec.OpenFiles[2].Draft))
	}
	if rec.FilesDraft == nil || *rec.FilesDraft != fits || rec.FilesDraftBase != "base-d" {
		t.Errorf("reader draft = %+v", rec.FilesDraft)
	}

	// A reader draft without a selected path cannot be applied.
	c2 := Clamp(Data{Tabs: []TabRecord{{Path: "/repo", FilesDraft: draft(fits)}}},
		Options{DefaultView: "Changes", DefaultSidebar: 280, MinSidebar: 240, MaxSidebar: 360})
	if c2.Tabs[0].FilesDraft != nil {
		t.Error("a reader draft without FilesSel survived")
	}
}

// TestClampDraftTotal caps the whole session's draft bytes.
func TestClampDraftTotal(t *testing.T) {
	big := strings.Repeat("x", MaxDraftBytes)
	files := make([]OpenFile, 0, 5)
	for i := range 5 {
		files = append(files, OpenFile{Kind: "code", Path: string(rune('a' + i)), Draft: &big})
	}
	c := Clamp(Data{Tabs: []TabRecord{{Path: "/repo", OpenFiles: files}}},
		Options{DefaultView: "Changes", DefaultSidebar: 280, MinSidebar: 240, MaxSidebar: 360})
	var total int
	for _, f := range c.Tabs[0].OpenFiles {
		if f.Draft != nil {
			total += len(*f.Draft)
		}
	}
	if total > MaxDraftTotal {
		t.Fatalf("draft total = %d, want <= %d", total, MaxDraftTotal)
	}
}

// countTermLeaves counts the tree's leaves.
func countTermLeaves(p *TermPane) int {
	if p == nil {
		return 0
	}
	if p.Axis != "columns" && p.Axis != "rows" {
		return 1
	}
	return countTermLeaves(p.First) + countTermLeaves(p.Second)
}

// TestClampTermPanes flattens a deep tree, keeps four leaves, normalizes
// ratios and clamps the focus index.
func TestClampTermPanes(t *testing.T) {
	tree := &TermPane{}
	for range 6 {
		tree = &TermPane{Axis: "columns", Ratio: 120, First: &TermPane{}, Second: tree}
	}
	d := Clamp(Data{TermPanes: tree, TermFocus: 99}, testOptions())
	if got := countTermLeaves(d.TermPanes); got != MaxTermPanes {
		t.Fatalf("leaves = %d, want %d", got, MaxTermPanes)
	}
	if d.TermPanes == nil || d.TermPanes.Ratio != 50 {
		t.Fatalf("ratio = %v, want 50", d.TermPanes)
	}
	if d.TermFocus != MaxTermPanes-1 {
		t.Fatalf("focus = %d, want %d", d.TermFocus, MaxTermPanes-1)
	}

	// A split missing one child collapses into the child that remains.
	d = Clamp(Data{TermPanes: &TermPane{Axis: "rows",
		First: &TermPane{Axis: "bogus", First: &TermPane{}}}}, testOptions())
	if d.TermPanes == nil || d.TermPanes.Axis != "" || d.TermFocus != 0 {
		t.Fatalf("collapsed tree = %+v focus=%d", d.TermPanes, d.TermFocus)
	}
	if got := countTermLeaves(d.TermPanes); got != 1 {
		t.Fatalf("collapsed leaves = %d, want 1", got)
	}
}

// TestClampTermRepos bounds the per-repository trees and repairs their
// focus without touching the reserved empty (welcome) key.
func TestClampTermRepos(t *testing.T) {
	d := Clamp(Data{TermRepos: map[string]TermTree{
		"/a": {Panes: &TermPane{Axis: "columns", First: &TermPane{}, Second: &TermPane{}}, Focus: 99},
		"/b": {Panes: nil, Focus: 2},
		"/c": {Panes: &TermPane{Axis: "bogus", First: &TermPane{}}, Focus: 5},
		"":   {Panes: &TermPane{}},
	}}, testOptions())
	if got := len(d.TermRepos); got != 3 {
		t.Fatalf("kept repos = %d, want 3: %+v", got, d.TermRepos)
	}
	if got := d.TermRepos["/a"].Focus; got != 1 {
		t.Errorf("focus = %d, want the last leaf", got)
	}
	if got := d.TermRepos["/c"].Focus; got != 0 {
		t.Errorf("collapsed focus = %d, want 0", got)
	}
	if _, ok := d.TermRepos[""]; !ok {
		t.Error("the welcome tree was dropped")
	}

	many := make(map[string]TermTree, MaxTermRepos+4)
	for i := range MaxTermRepos + 4 {
		many[fmt.Sprintf("/r%02d", i)] = TermTree{Panes: &TermPane{}}
	}
	d = Clamp(Data{TermRepos: many}, testOptions())
	if got := len(d.TermRepos); got != MaxTermRepos {
		t.Fatalf("kept repos = %d, want %d", got, MaxTermRepos)
	}
	if _, ok := d.TermRepos["/r00"]; !ok {
		t.Error("the cap did not keep the deterministic first roots")
	}
	d = Clamp(Data{Tabs: []TabRecord{{Path: "/r19"}}, TermRepos: many}, testOptions())
	if _, ok := d.TermRepos["/r19"]; !ok {
		t.Error("the cap dropped the window's own repository")
	}
}

// TestClampCompareRefs keeps a compare tab's revisions and labels and
// drops one without a base revision.
func TestClampCompareRefs(t *testing.T) {
	if !KnownKind("compare") {
		t.Fatal("compare is not a known tab kind")
	}
	d := Clamp(Data{Tabs: []TabRecord{{
		Path: "/repo",
		OpenFiles: []OpenFile{
			{Kind: "compare", Path: "main..feature", Compare: &CompareRefs{
				Base: "main", Head: "feature", BaseLabel: "main", HeadLabel: "feature", Selected: "a.go",
			}},
			{Kind: "compare", Path: "broken", Compare: &CompareRefs{}},
			{Kind: "compare", Path: "norefs"},
		},
	}}}, testOptions())
	opens := d.Tabs[0].OpenFiles
	if len(opens) != 1 {
		t.Fatalf("kept opens = %+v, want the one valid compare tab", opens)
	}
	got := opens[0].Compare
	if got == nil || got.Base != "main" || got.Head != "feature" ||
		got.BaseLabel != "main" || got.HeadLabel != "feature" || got.Selected != "a.go" {
		t.Errorf("compare refs = %+v", got)
	}
}
