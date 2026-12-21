package serow

// history_rebuild_test.go pins the History list's signal-driven refresh:
// a walk landing last published its rows, so re-walking the same query
// updates the list without remaking the page.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/watch"
)

func TestHistoryRefreshDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		loaded, has := wt.historyStates()
		if loaded && has && wt.statusLoadedNow() {
			break
		}
	}
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("commit 6:") {
		t.Fatalf("the history rows never showed: %v", tr.Texts())
	}
	ver := app.ver.Peek()
	// The same query re-runs the walk; its rows republish through the
	// list's signal, so the page (and the hover it may be showing) stands.
	wt.reloadHistory("")
	for {
		busy, _ := wt.historyPageNow()
		if !busy {
			break
		}
		pump(tr, 1)
		if time.Now().After(deadline) {
			t.Fatalf("the refresh never landed")
		}
	}
	pump(tr, 3)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a history refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("commit 6:") {
		t.Fatalf("the refreshed list lost its rows: %v", tr.Texts())
	}
}

// TestStashRefreshDoesNotRebuild pins the same contract for the stash
// list: a quiet refresh republishes rows and leaves the page standing.
func TestStashRefreshDoesNotRebuild(t *testing.T) {
	tr, _ := amendSetupWith(t, true)
	t.Cleanup(resetAppState)
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if len(wt.stashesSnapshot()) > 0 && wt.statusLoadedNow() {
			break
		}
	}
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 4)
	if _, ok := tr.Find("stash@{0}"); !ok {
		t.Fatalf("the stash rows never showed: %v", tr.Texts())
	}
	ver := app.ver.Peek()
	wt.loadStashes(true)
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a stash refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if _, ok := tr.Find("stash@{0}"); !ok {
		t.Fatalf("the refreshed list lost its rows: %v", tr.Texts())
	}
}

// TestGraphRefreshDoesNotRebuild pins the same contract for Graph: the
// published commit/layout pairs update the lanes in place.
func TestGraphRefreshDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		loaded, has := wt.historyStates()
		if loaded && has && wt.statusLoadedNow() {
			break
		}
	}
	wt.viewSel = viewGraph
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("commit 6:") {
		t.Fatalf("the graph rows never showed: %v", tr.Texts())
	}
	ver := app.ver.Peek()
	wt.reloadHistory("")
	for {
		busy, _ := wt.historyPageNow()
		if !busy {
			break
		}
		pump(tr, 1)
		if time.Now().After(deadline) {
			t.Fatalf("the refresh never landed")
		}
	}
	pump(tr, 3)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a graph refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("commit 6:") {
		t.Fatalf("the refreshed graph lost its rows: %v", tr.Texts())
	}
}

// TestSyncRefreshDoesNotRebuild pins the status bar's arrows: a sync
// landing moves them through their binding, not a page remount.
func TestSyncRefreshDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(syncGitRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if tr.HasText("↑1") && tr.HasText("↓1") && wt.statusLoadedNow() {
			break
		}
	}
	if !tr.HasText("↑1") || !tr.HasText("↓1") {
		t.Fatalf("the arrows never showed: %v", tr.Texts())
	}
	pump(tr, 2)
	ver := app.ver.Peek()
	wt.loadSync()
	pump(tr, 3)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a sync refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("↑1") || !tr.HasText("↓1") {
		t.Fatalf("the refreshed arrows lost their drift: %v", tr.Texts())
	}
}

// TestBranchListingRefreshDoesNotRebuild pins the branch picker's
// signal-driven listing: a listing landing under an open picker paints
// the new rows in place, leaving the page standing.
func TestBranchListingRefreshDoesNotRebuild(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	dir := flt2Repo(t, 2) // main, b01, b02
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		loaded, has := wt.historyStates()
		if loaded && has && wt.statusLoadedNow() && wt.branchName() == "main" {
			break
		}
	}
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch widget never showed: %v", err)
	}
	landed := false
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		_, landed = tr.Find("b01")
	}
	if !landed {
		t.Fatalf("the picker's rows never landed: %v", tr.Texts())
	}
	pump(tr, 3)
	ver := app.ver.Peek()
	// A re-read of the same listing publishes through the signal; it does
	// not invalidate, so the page (and any open picker) stands.
	wt.loadBranches()
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a branch listing rebuilt the page (ver %d -> %d)", ver, got)
	}
	// A listing that carries one more branch paints the new row in place.
	wt.publishBranches([]string{"main", "b01", "b02", "zzz"}, "main")
	pump(tr, 4)
	if !tr.HasText("zzz") {
		t.Fatalf("the refreshed listing never showed zzz: %v", tr.Texts())
	}
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a branch landing rebuilt the page (ver %d -> %d)", ver, got)
	}
}

// TestFileHistoryLandingDoesNotRebuild pins the lane's signal-driven
// walk: a landing swaps the skeleton for the rows in place, leaving the
// page (and its hover) standing.
func TestFileHistoryLandingDoesNotRebuild(t *testing.T) {
	tr, tab, _ := openFileHistFlow(t)
	enterFileHistory(t, tr, tab, "top.go")
	pump(tr, 3)
	tab.mu.Lock()
	head, path := tab.treeHead, tab.fileHistPath
	tab.mu.Unlock()
	if head == "" || path == "" {
		t.Fatalf("the lane never bound (head %q path %q)", head, path)
	}
	ver := app.ver.Peek()
	// Re-running the walk lands the same rows through the signal; the
	// page must not be remade for it.
	tab.loadFileHistory(head, path)
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a file-history landing rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("the second touch") {
		t.Fatalf("the lane lost its rows after the landing: %v", tr.Texts())
	}
}

// TestPureWorktreeWatchDoesNotRebuild pins the watcher's quiet path: a
// worktree-text batch reloads status and republishes rows/marks, but does
// not remake the page in either the Changes view (rows via the published
// signal) or the Files view (the tree's marks follow the status version).
func TestPureWorktreeWatchDoesNotRebuild(t *testing.T) {
	for _, tc := range []struct {
		name string
		view viewKind
	}{
		{"changes", viewChanges},
		{"files", viewFiles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetAppState()
			t.Cleanup(resetAppState)
			dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(1100), float32(720))
			wt := app.tab()
			wt.viewSel = tc.view
			app.invalidate()
			deadline := time.Now().Add(slowWait(8 * time.Second))
			for time.Now().Before(deadline) {
				pump(tr, 3)
				loaded, has := wt.historyStates()
				ok := loaded && has && wt.statusLoadedNow()
				if tc.view == viewFiles {
					_, treeLoaded, treeBusy, _ := wt.treeListing("")
					ok = ok && treeLoaded && !treeBusy
				}
				if ok {
					break
				}
			}
			pump(tr, 3)
			ver := app.ver.Peek()
			gen := wt.statusGenNow()
			wt.landWatchEvent(watch.Event{Worktree: true, Changed: []string{"a.txt"}})
			watchDeadline := time.Now().Add(slowWait(8 * time.Second))
			for time.Now().Before(watchDeadline) && wt.statusGenNow() == gen {
				pump(tr, 1)
				time.Sleep(5 * time.Millisecond)
			}
			if wt.statusGenNow() == gen {
				t.Fatal("the watcher's status reload never landed")
			}
			pump(tr, 4)
			if got := app.ver.Peek(); got != ver {
				t.Fatalf("a pure worktree batch rebuilt the page (ver %d -> %d)", ver, got)
			}
			if tc.view == viewFiles && !tr.HasText("a.txt") {
				t.Fatalf("the tree lost its row: %v", tr.Texts())
			}
		})
	}
}

// TestDiffTabRefollowsQuietLanding pins the landing-side follow: staging a
// pinned file while the staged side stays non-empty is not a face change,
// so nothing else would remake the page — the landing must re-aim the diff
// tab itself and load the new side.
func TestDiffTabRefollowsQuietLanding(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/b.txt", "b\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "seed")
	// Keep the staged side non-empty so staging b.txt is not a face change.
	if err := writeWorktreeFile(dir+"/a.txt", "a2\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "a.txt")
	// b.txt stays worktree-only; its diff tab pins the worktree side.
	if err := writeWorktreeFile(dir+"/b.txt", "b2\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tab := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if tab.statusLoadedNow() && tr.HasText("b.txt") {
			break
		}
	}
	app.openDiffTab(tab, "b.txt", false)
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileDiff {
		t.Fatalf("the diff tab never opened")
	}
	ft.diffMode = diffWorktree
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffKey("b.txt", false))
	ver := app.ver.Peek()
	// Stage b.txt externally: the set stays non-empty and staged stays
	// non-empty, so the landing must re-aim the tab itself.
	gitRun(t, dir, "add", "b.txt")
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.loadStatus()
		pump(tr, 2)
		if hasPath(tab.stagedSnapshot(), "b.txt") && !hasPath(tab.unstagedSnapshot(), "b.txt") {
			break
		}
	}
	if ft.diffMode != diffStaged {
		t.Fatalf("the pinned tab stayed on %v, want Staged (landing follow missed)", ft.diffMode)
	}
	waitDiffKey(t, tr, tab, diffKey("b.txt", true))
	pump(tr, 3)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a diff side follow rebuilt the page (ver %d -> %d)", ver, got)
	}
}

// TestStatusRefreshDoesNotRebuild pins the Changes list's signal-driven
// refresh: a landed working set moves the rows, the counts and the tail
// note through their bindings, not a page remount.
func TestStatusRefreshDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := writeWorktreeFile(dir+"/a.txt", "a\nb\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if wt.statusLoadedNow() && tr.HasText("a.txt") {
			break
		}
	}
	if !tr.HasText("0 of 1 staged") {
		t.Fatalf("the row foot never showed: %v", tr.Texts())
	}
	pump(tr, 2)
	ver := app.ver.Peek()
	// A second file appears in the working set; the landing republishes
	// rows and counts, and the page stands.
	wt.landStatus(func() {}, nil, []git.FileEntry{
		{Path: "a.txt", Marks: " M"},
		{Path: "b.txt", Marks: " M"},
	}, nil)
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a status refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("b.txt") {
		t.Fatalf("the refreshed list lost the new row: %v", tr.Texts())
	}
	if !tr.HasText("0 of 2 staged") {
		t.Fatalf("the tail note did not follow the count: %v", tr.Texts())
	}
}

// TestStatusLoadDoesNotRebuild pins the whole loader, not just the
// landing: a quiet status read (the watcher's common pass, no viewer
// pinned) publishes and keeps the page, so neither the read's start nor
// the branch re-read on its tail may ask for a remount.
func TestStatusLoadDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := writeWorktreeFile(dir+"/a.txt", "a\nb\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		loaded, has := wt.historyStates()
		if loaded && has && wt.statusLoadedNow() && wt.branchName() == "main" {
			break
		}
	}
	pump(tr, 3)
	ver := app.ver.Peek()
	// The real loader, run to completion: the same working set lands, so
	// no face changes and nothing a viewer follows, so the page stands.
	wt.loadStatus()
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a quiet status load rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("a.txt") {
		t.Fatalf("the reloaded list lost its row: %v", tr.Texts())
	}
}
