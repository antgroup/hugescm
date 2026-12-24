package session

import (
	"fmt"
	"reflect"
	"testing"
)

func TestClampTabBoundsAndActive(t *testing.T) {
	tabs := []TabRecord{{Path: ""}, {Path: "/a"}, {Path: "/a"}, {Path: "/b"}}
	for i := range 40 {
		tabs = append(tabs, TabRecord{Path: fmt.Sprintf("/t%02d", i)})
	}
	d := Clamp(Data{
		View:     "unknown",
		SidebarW: 999,
		Active:   999,
		Tabs:     tabs,
	}, testOptions())
	if d.View != "Changes" && d.View != testOptions().DefaultView {
		t.Errorf("unknown view = %q, want default", d.View)
	}
	if d.SidebarW != MaxSidebar {
		t.Errorf("sidebar = %v, want max %v", d.SidebarW, MaxSidebar)
	}
	if len(d.Tabs) != MaxTabs {
		t.Fatalf("kept tabs = %d, want %d", len(d.Tabs), MaxTabs)
	}
	if d.Tabs[0].Path != "/a" || d.Tabs[1].Path != "/b" {
		t.Errorf("deduped tabs = %q, %q", d.Tabs[0].Path, d.Tabs[1].Path)
	}
	if d.Active != MaxTabs-1 {
		t.Errorf("active = %d, want %d", d.Active, MaxTabs-1)
	}

	d = Clamp(Data{Active: -5}, testOptions())
	if d.Active != 0 {
		t.Errorf("empty session active = %d, want 0", d.Active)
	}
	if d.SidebarW != testOptions().DefaultSidebar {
		t.Errorf("default sidebar = %v, want %v", d.SidebarW, testOptions().DefaultSidebar)
	}
	if got := Clamp(Data{SidebarW: 50}, testOptions()).SidebarW; got != MinSidebar {
		t.Errorf("small sidebar = %v, want %v", got, MinSidebar)
	}
}

func TestClampClosedTerminalFolds(t *testing.T) {
	d := Clamp(Data{
		TermOpen:      false,
		TermCollapsed: true,
		TermZoomed:    true,
		TermH:         10,
	}, testOptions())
	if d.TermCollapsed || d.TermZoomed {
		t.Errorf("closed terminal kept folds: collapsed=%v zoomed=%v", d.TermCollapsed, d.TermZoomed)
	}
	if d.TermH != testOptions().TermMin {
		t.Errorf("term height = %v, want min %v", d.TermH, testOptions().TermMin)
	}
	open := Clamp(Data{TermOpen: true, TermCollapsed: true, TermZoomed: true}, testOptions())
	if !open.TermCollapsed || !open.TermZoomed {
		t.Errorf("open terminal lost folds: %+v", open)
	}
}

func TestClampSearchHistoryCap(t *testing.T) {
	var history []string
	for i := range MaxSearchHistory + 5 {
		history = append(history, fmt.Sprintf(" q%02d ", i))
	}
	history = append(history, "q00", "", "  ")
	d := Clamp(Data{SearchHistory: history}, testOptions())
	if len(d.SearchHistory) != MaxSearchHistory {
		t.Fatalf("search history = %d, want %d", len(d.SearchHistory), MaxSearchHistory)
	}
	if d.SearchHistory[0] != "q00" {
		t.Errorf("first query = %q, want q00", d.SearchHistory[0])
	}
	for i := 1; i < len(d.SearchHistory); i++ {
		if d.SearchHistory[i] == d.SearchHistory[i-1] {
			t.Errorf("duplicate query %q survived", d.SearchHistory[i])
		}
	}

	recent := make([]string, 0, TopRepos+5)
	for i := range TopRepos + 5 {
		recent = append(recent, fmt.Sprintf("/r%02d", i))
	}
	recent = append(recent, "", "/r00")
	d = Clamp(Data{RecentRepos: recent}, testOptions())
	if len(d.RecentRepos) != TopRepos || d.RecentRepos[0] != "/r00" {
		t.Errorf("recents = %d (%v...), want %d starting /r00", len(d.RecentRepos), d.RecentRepos[:min(2, len(d.RecentRepos))], TopRepos)
	}
}

func TestClampActiveFileAndKinds(t *testing.T) {
	if !KnownKind("code") || !KnownKind("diff") || !KnownKind("preview") || !KnownKind("compare") {
		t.Error("KnownKind rejected a valid kind")
	}
	if KnownKind("") || KnownKind("meta") {
		t.Error("KnownKind accepted an invalid kind")
	}
	cases := []struct {
		i, n, want int
	}{
		{-1, 3, -1}, {0, 3, 0}, {2, 3, 2}, {3, 3, -1}, {0, 0, -1},
	}
	for _, tc := range cases {
		if got := ClampActiveFile(tc.i, tc.n); got != tc.want {
			t.Errorf("ClampActiveFile(%d, %d) = %d, want %d", tc.i, tc.n, got, tc.want)
		}
	}
}

func TestClampCompareRefsTruncation(t *testing.T) {
	long := make([]byte, 600)
	for i := range long {
		long[i] = 'a'
	}
	d := Clamp(Data{Tabs: []TabRecord{{
		Path: "/repo",
		OpenFiles: []OpenFile{{
			Kind: "compare", Path: "main..feature",
			Compare: &CompareRefs{Base: string(long), Head: " feature ", BaseLabel: "", HeadLabel: "x"},
		}},
	}}}, testOptions())
	got := d.Tabs[0].OpenFiles[0].Compare
	if got == nil || len(got.Base) != 512 || got.Head != "feature" || got.Selected != "" {
		t.Errorf("clamped compare refs = %+v", got)
	}
	if !reflect.DeepEqual(d.Tabs[0].OpenFiles[0].Path, "main..feature") {
		t.Errorf("compare path = %q", d.Tabs[0].OpenFiles[0].Path)
	}
}
