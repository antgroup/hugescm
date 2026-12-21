package serow

// groupdiff_test.go covers the group review tab: one comparison side as
// a walkable set with a file navigator and a vanishing-file follow.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/ui"
)

// groupDiffRepo commits three files, then leaves a.go and c.go changed in
// the worktree and b.go staged.
func groupDiffRepo(t *testing.T) string {
	t.Helper()
	dir := scratchGitRepo(t, map[string]string{
		"a.go": "package a\n\nfunc a() {}\n",
		"b.go": "package b\n\nfunc b() {}\n",
		"c.go": "package c\n\nfunc c() {}\n",
	})
	for name, body := range map[string]string{
		"a.go": "package a\n\n// worktree edit\nfunc a() {}\n",
		"c.go": "package c\n\n// worktree edit\nfunc c() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package b\n\n// staged edit\nfunc b() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "b.go")
	return dir
}

// openGroupFlow boots the app on the group fixture and waits for status.
func openGroupFlow(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := groupDiffRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	tab := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tab.statusLoadedNow() {
		pump(tr, 2)
	}
	if !tab.statusLoadedNow() {
		t.Fatalf("status never loaded")
	}
	return tr, tab, dir
}

func TestGroupDiffPaths(t *testing.T) {
	tab := &workspaceTab{}
	tab.staged = []git.FileEntry{{Path: "b.go"}, {Path: "src/s.go"}}
	tab.unstaged = []git.FileEntry{{Path: "a.go"}, {Path: "src/u.go"}}
	if got := tab.groupDiffPaths(diffWorktree, ""); len(got) != 2 || got[0] != "a.go" || got[1] != "src/u.go" {
		t.Errorf("worktree set = %v", got)
	}
	if got := tab.groupDiffPaths(diffStaged, ""); len(got) != 2 || got[0] != "b.go" {
		t.Errorf("staged set = %v", got)
	}
	if got := tab.groupDiffPaths(diffAll, ""); len(got) != 4 {
		t.Errorf("all set = %v, want four paths", got)
	}
	if got := tab.groupDiffPaths(diffAll, "src"); len(got) != 2 || got[0] != "src/s.go" || got[1] != "src/u.go" {
		t.Errorf("src set = %v", got)
	}
	if got := tab.groupDiffPaths(diffAll, "sr"); len(got) != 0 {
		t.Errorf("a prefix that is not a folder matched %v", got)
	}
}

func TestGroupDiffNavigator(t *testing.T) {
	tr, tab, _ := openGroupFlow(t)
	// Open the worktree side from the list head's review menu.
	if err := tr.Click("Review changes"); err != nil {
		t.Fatalf("review button: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Review worktree changes"); err != nil {
		t.Fatalf("worktree menu item: %v", err)
	}
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || !ft.group || ft.diffMode != diffWorktree {
		t.Fatalf("the worktree group tab never opened: %+v", ft)
	}
	if ft.path != diffKey("a.go", false) {
		t.Errorf("the group opened on %q, want a.go", ft.path)
	}
	waitDiffKey(t, tr, tab, diffKey("a.go", false))

	// Next walks the set in status order; the last file's next is inert.
	if err := tr.Click("Next file"); err != nil {
		t.Fatalf("next file: %v", err)
	}
	pump(tr, 4)
	if ft.path != diffKey("c.go", false) {
		t.Errorf("after next, the group shows %q, want c.go", ft.path)
	}
	waitDiffKey(t, tr, tab, diffKey("c.go", false))
	tr.Click("Next file") // disabled: no move
	pump(tr, 2)
	if ft.path != diffKey("c.go", false) {
		t.Errorf("a disabled next moved the group to %q", ft.path)
	}

	// The position chip opens the whole set.
	if err := tr.Click("Group file: 2 of 2"); err != nil {
		t.Fatalf("position chip: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "a.go"); err != nil {
		t.Fatalf("file menu item: %v", err)
	}
	pump(tr, 4)
	if ft.path != diffKey("a.go", false) {
		t.Errorf("the file menu left the group on %q", ft.path)
	}
}

func TestGroupDiffSidesAndFollow(t *testing.T) {
	tr, tab, dir := openGroupFlow(t)
	app.openGroupDiffTab(tab, diffStaged, "", "")
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || !ft.group || ft.diffMode != diffStaged || ft.path != diffKey("b.go", true) {
		t.Fatalf("the staged group = %+v", ft)
	}
	waitDiffKey(t, tr, tab, diffKey("b.go", true))

	// Re-aim the same tab at the All side; one tab per side/scope.
	app.openGroupDiffTab(tab, diffAll, "", "")
	pump(tr, 4)
	if got := len(tab.openFiles); got != 2 {
		t.Fatalf("opening two group sides left %d tabs, want 2", got)
	}
	ft = tab.activeFileTab()
	if ft.diffMode != diffAll || ft.path != diffAll.key("a.go") {
		t.Fatalf("the all group = %+v", ft)
	}
	waitDiffKey(t, tr, tab, diffAll.key("a.go"))

	// The worktree side follows a vanished file to its neighbour.
	app.openGroupDiffTab(tab, diffWorktree, "", "")
	pump(tr, 4)
	ft = tab.activeFileTab()
	if ft.path != diffKey("a.go", false) {
		t.Fatalf("the worktree group = %+v", ft)
	}
	gitRun(t, dir, "checkout", "--", "a.go") // a.go leaves the side
	waitStatus(t, tr, tab, func() bool { return !hasPath(tab.unstagedSnapshot(), "a.go") })
	pump(tr, 4)
	if ft.path != diffKey("c.go", false) {
		t.Errorf("a vanished file left the group on %q, want c.go", ft.path)
	}
}

func TestGroupDiffSession(t *testing.T) {
	tr, tab, _ := openGroupFlow(t)
	app.openGroupDiffTab(tab, diffStaged, "src/x.go", "")
	pump(tr, 2)
	// The prefix-scoped tab is unique by side and scope, not by file.
	app.openGroupDiffTab(tab, diffStaged, "", "src")
	pump(tr, 2)
	if got := len(tab.openFiles); got != 2 {
		t.Fatalf("a folder-scoped group collided with the whole side: %d tabs", got)
	}
	ft := tab.activeFileTab()
	if !ft.group || ft.groupPrefix != "src" || ft.diffMode != diffStaged {
		t.Fatalf("the folder group = %+v", ft)
	}

	// The session keeps the group flag, side and scope; the side comes
	// back from the key's prefix.
	app.openGroupDiffTab(tab, diffWorktree, "b.go", "")
	pump(tr, 2)
	rec := session.TabRecord{Path: tab.root, View: viewNames[viewChanges], OpenFiles: []session.OpenFile{
		{Kind: "diff", Path: diffKey("b.go", false), Group: true},
	}}
	wt := &workspaceTab{root: tab.root}
	app.applySessionTab(wt, rec)
	if len(wt.openFiles) != 1 || !wt.openFiles[0].group || wt.openFiles[0].diffMode != diffWorktree {
		t.Fatalf("the restored group tab = %+v", wt.openFiles)
	}
}

// TestGroupDiffPNG writes the group review face for both appearances.
func TestGroupDiffPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tr, tab, _ := openGroupFlow(t)
		tr.SetDark(dark)
		app.openGroupDiffTab(tab, diffWorktree, "", "")
		pump(tr, 8)
		writeShot(t, "../../bin/serow/group-diff-"+name+".png", tr)
	}
}
