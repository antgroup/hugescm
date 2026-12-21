package serow

// pane_rebuild_test.go pins the last faces that used to remake the page
// on a doc or diff landing: the code tab, the Files reader and the
// Changes pane diff now repaint through paneVer in place.

import (
	"testing"
	"time"
)

// TestCodeTabRefreshDoesNotRebuild pins the code tab's in-place doc
// landing: a status refresh marks the worktree doc stale and reloads it,
// and the page (rail, status bar, tab row) stands while the face takes
// the fresh snapshot.
func TestCodeTabRefreshDoesNotRebuild(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "top.go")
	pump(tr, 8)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		landed := tab.readerDoc != nil && tab.readerDoc.FromWorktree && tab.activeFileTab() != nil &&
			tab.activeFileTab().ed != nil
		tab.mu.Unlock()
		if landed && tab.statusLoadedNow() {
			break
		}
		pump(tr, 2)
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 3)
	tab.mu.Lock()
	before := tab.readerDoc
	tab.mu.Unlock()
	if before == nil {
		t.Fatal("the code tab's doc never landed")
	}
	ver := app.ver.Peek()
	gen := tab.statusGenNow()
	tab.loadStatus()
	for time.Now().Before(deadline) && tab.statusGenNow() == gen {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	for time.Now().Before(deadline) && (tab.readerStaleNow() || tab.readerBusyNow()) {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a code tab doc landing rebuilt the page (ver %d -> %d)", ver, got)
	}
	tab.mu.Lock()
	after := tab.readerDoc
	tab.mu.Unlock()
	if after == nil || after == before {
		t.Fatal("the status landing did not re-read the code tab's doc")
	}
	if !tr.HasText("Code editor") {
		t.Fatalf("the code face vanished on the refresh: %v", tr.Texts())
	}
}

// TestFilesReaderRefreshDoesNotRebuild pins the fallback reader's
// in-place doc landing: the Files face stands while its editor takes the
// reloaded doc.
func TestFilesReaderRefreshDoesNotRebuild(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	before := readerPick(t, tr, tab, "hero.go")
	pump(tr, 3)
	ver := app.ver.Peek()
	gen := tab.statusGenNow()
	tab.loadStatus()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && tab.statusGenNow() == gen {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	for time.Now().Before(deadline) && (tab.readerStaleNow() || tab.readerBusyNow()) {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a Files reader doc landing rebuilt the page (ver %d -> %d)", ver, got)
	}
	tab.mu.Lock()
	after := tab.readerDoc
	tab.mu.Unlock()
	if after == nil || after == before {
		t.Fatal("the status landing did not re-read the reader doc")
	}
	if !tr.HasText("Code editor") {
		t.Fatalf("the reader face vanished on the refresh: %v", tr.Texts())
	}
}

// TestChangesPaneDiffRefreshDoesNotRebuild pins the Changes pane's
// in-place diff landing: staging a file externally re-aims the shown
// diff to the other side, and the loaded pair repaints the pane instead
// of remaking the page.
func TestChangesPaneDiffRefreshDoesNotRebuild(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	for len(tab.openFiles) > 0 {
		app.closeFileTab(tab, 0)
	}
	pump(tr, 4)
	if tab.selFile != "code.go" {
		t.Fatalf("the Changes selection left with the tab: %q", tab.selFile)
	}
	// Pin the shown diff to the worktree side, then stage externally: the
	// landing follows the side to Staged and loads a fresh pair.
	tab.diffMode, tab.diffModePath = diffWorktree, "code.go"
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
	pump(tr, 3)
	ver := app.ver.Peek()
	gitRun(t, dir, "add", "code.go")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.loadStatus()
		pump(tr, 2)
		if hasPath(tab.stagedSnapshot(), "code.go") && !hasPath(tab.unstagedSnapshot(), "code.go") {
			break
		}
	}
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a Changes pane diff landing rebuilt the page (ver %d -> %d)", ver, got)
	}
}
