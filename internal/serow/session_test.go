package serow

// session_test.go pins the session sanitizer and mapping helpers.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/session"
)

func TestClampSession(t *testing.T) {
	d := clampSession(session.Data{
		View:     "Nowhere",
		SidebarW: 50,
		TermTabs: -4,
		TermTab:  7,
		RecentRepos: []string{
			"/one", "/one", "", "/two", "/one", "/two", "/three",
		},
	})
	if d.View != viewNames[viewChanges] {
		t.Errorf("bogus view = %q", d.View)
	}
	if d.SidebarW != sessMinSidebar {
		t.Errorf("sidebarW 50 clamped to %v", d.SidebarW)
	}
	if d.TermTabs != 0 || d.TermTab != 0 {
		t.Errorf("negative tabs = %d/%d", d.TermTabs, d.TermTab)
	}
	if len(d.RecentRepos) != 3 || d.RecentRepos[0] != "/one" {
		t.Errorf("deduped recents = %v", d.RecentRepos)
	}

	d2 := clampSession(session.Data{
		TermTabs: 99, TermTab: 40,
		RecentRepos: []string{"/a", "/b", "/a", "/c", "/b", "/c", "/d",
			"/e", "/f", "/g", "/h", "/i", "/j", "/k", "/l", "/m", "/n",
			"/o", "/p", "/q", "/r", "/s", "/t"},
	})
	if d2.TermTabs != sessMaxTabs || d2.TermTab != sessMaxTabs-1 {
		t.Errorf("huge tabs = %d/%d", d2.TermTabs, d2.TermTab)
	}
	if len(d2.RecentRepos) != sessTopRepos {
		t.Fatalf("recents = %d, want %d", len(d2.RecentRepos), sessTopRepos)
	}
	seen := map[string]bool{}
	for _, r := range d2.RecentRepos {
		if seen[r] {
			t.Errorf("duplicate recent %q", r)
		}
		seen[r] = true
	}
	if d2.RecentRepos[0] != "/a" {
		t.Errorf("first recent = %q", d2.RecentRepos[0])
	}
	if d3 := clampSession(session.Data{}); d3.SidebarW != sizes().List {
		t.Errorf("default sidebarW = %v, want %v", d3.SidebarW, sizes().List)
	}

	// The old "Doctor" view name migrates to Diagnostics.
	d4 := clampSession(session.Data{View: "Doctor", Tabs: []session.TabRecord{{Path: "/repo", View: "Doctor"}}})
	if d4.View != "Diagnostics" || d4.Tabs[0].View != "Diagnostics" {
		t.Errorf("legacy view names = %q / %q", d4.View, d4.Tabs[0].View)
	}

	// File tabs: unknown kinds, empty paths, duplicates and retired rev
	// tabs drop; the cap truncates in order; stale active indexes fall
	// to -1 while a kept index survives.
	d5 := clampSession(session.Data{Tabs: []session.TabRecord{{
		Path: "/repo",
		OpenFiles: []session.OpenFile{
			{Kind: "code", Path: "a.go"},
			{Kind: "code", Path: ""},
			{Kind: "meta", Path: "b.go"},
			{Kind: "diff", Path: "S:a.go"},
			{Kind: "code", Path: "a.go"},
			{Kind: "code", Path: "old.go", Rev: "HEAD~1"},
		},
		ActiveFile: 3,
	}}})
	opens := d5.Tabs[0].OpenFiles
	if len(opens) != 2 || opens[0].Path != "a.go" || opens[1].Path != "S:a.go" {
		t.Errorf("kept open files = %+v", opens)
	}
	if d5.Tabs[0].ActiveFile != -1 {
		t.Errorf("stale active index = %d, want -1 (dropped rows shift the set)", d5.Tabs[0].ActiveFile)
	}
	overflow := make([]session.OpenFile, 0, sessMaxOpenFiles+4)
	for i := range sessMaxOpenFiles + 4 {
		overflow = append(overflow, session.OpenFile{Kind: "code", Path: fmt.Sprintf("dir/%02d.go", i)})
	}
	d6 := clampSession(session.Data{Tabs: []session.TabRecord{{Path: "/repo", OpenFiles: overflow, ActiveFile: 23}}})
	if len(d6.Tabs[0].OpenFiles) != sessMaxOpenFiles {
		t.Errorf("cap kept %d, want %d", len(d6.Tabs[0].OpenFiles), sessMaxOpenFiles)
	}
	if d6.Tabs[0].ActiveFile != 23 {
		t.Errorf("active index inside kept set = %d, want 23", d6.Tabs[0].ActiveFile)
	}
	if d7 := clampSession(session.Data{Tabs: []session.TabRecord{{Path: "/repo"}}}); d7.Tabs[0].ActiveFile != -1 {
		t.Errorf("empty set active index = %d, want -1", d7.Tabs[0].ActiveFile)
	}
}

func TestSessKindRoundTrip(t *testing.T) {
	for _, k := range []fileTabKind{fileCode, fileDiff, filePreview, fileCompare} {
		name, ok := sessKindName(k)
		if !ok {
			t.Fatalf("sessKindName(%v) rejected a live kind", k)
		}
		back, ok := sessKind(name)
		if !ok || back != k {
			t.Errorf("%v -> %q -> %v (%v)", k, name, back, ok)
		}
	}
	if _, ok := sessKind("unknown"); ok {
		t.Error("sessKind accepted an unknown name")
	}
	if _, ok := sessKindName(fileTabKind(99)); ok {
		t.Error("sessKindName accepted an unknown kind")
	}
}

func TestViewFromName(t *testing.T) {
	if got := viewFromName("Doctor"); got != viewDiagnostics {
		t.Errorf("Doctor = %v, want diagnostics", got)
	}
	for i, name := range viewNames {
		if got := viewFromName(name); got != viewKind(i) {
			t.Errorf("%s = %v, want %v", name, got, viewKind(i))
		}
	}
	if got := viewFromName("Nowhere"); got != viewChanges {
		t.Errorf("unknown view = %v, want changes", got)
	}
}

func TestOpenDirListAndSet(t *testing.T) {
	m := map[string]bool{"z": true, "a": true, "": true, "closed": false}
	dirs := openDirList(m)
	if len(dirs) != 2 || dirs[0] != "a" || dirs[1] != "z" {
		t.Errorf("openDirList = %v, want [a z]", dirs)
	}
	back := openDirSet(dirs)
	if len(back) != 2 || !back["a"] || !back["z"] {
		t.Errorf("openDirSet = %v", back)
	}
	if openDirList(nil) != nil || openDirSet(nil) != nil {
		t.Error("empty sets did not stay nil")
	}
}

func TestStashIndex(t *testing.T) {
	cases := map[string]int{"stash@{0}": 0, "stash@{12}": 12, "": -1, "stash@{x}": -1, "main": -1}
	for in, want := range cases {
		if got := stashIndex(in); got != want {
			t.Errorf("stashIndex(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestSessionFileAlive(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !sessionFileAlive(root, "code", "a.go", nil) {
		t.Error("an existing file reads dead")
	}
	if sessionFileAlive(root, "code", "missing.go", nil) {
		t.Error("a missing file reads alive")
	}
	draft := "unsaved"
	if !sessionFileAlive(root, "code", "missing.go", &draft) {
		t.Error("a deleted file with a draft lost its seat")
	}
	if !sessionFileAlive(root, "diff", "missing.go", nil) {
		t.Error("a diff tab should survive a missing worktree file")
	}
	if !sessionFileAlive(root, "compare", "any..refs", nil) {
		t.Error("a compare tab with a path reads dead")
	}
	if sessionFileAlive(root, "compare", "", nil) || sessionFileAlive(root, "code", "", nil) {
		t.Error("an empty path reads alive")
	}
}

func TestMarshalSession(t *testing.T) {
	body, err := marshalSession(session.Data{Version: session.Version, View: "Changes"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(body), "\n") || !strings.Contains(string(body), `"view": "Changes"`) {
		t.Errorf("marshalSession = %q", body)
	}
}
