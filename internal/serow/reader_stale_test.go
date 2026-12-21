package serow

// reader_stale_test.go pins the reader's stale-while-revalidate path: a
// status landing asks for a fresh worktree doc, but the face keeps the old
// one until the new read arrives, so previews never blink to a skeleton.

import (
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/egoist/mygo/ui"
)

// TestOpenFileNeverFlashesSkeleton pins the first frame of an uncached
// open: the tree click paints the bare reader paper, not the loading
// bars. The doc lands on the next frame, so the open reads as instant
// instead of a one-frame skeleton flash.
func TestOpenFileNeverFlashesSkeleton(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	// Fresh boot selects nothing: top.go has no cached doc yet.
	row, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("top.go row never showed: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	// The click's settle is the frame the user sees first.
	pane, ok := tr.Find("reader pane")
	if !ok {
		t.Fatalf("the reader pane never showed: %v", tr.Texts())
	}
	bar := r7rgb(tokens(true).Hairline)
	// The pane element spans the tab row too; scan only the face below it.
	sz := sizes()
	body := ui.Rect{
		X: pane.X + 20, Y: pane.Y + sz.TabRowH + 12,
		W: pane.W - 40, H: pane.H - sz.TabRowH - 32,
	}
	if n := r7Count(tr.Image(), body, bar); n > 0 {
		t.Fatalf("the open's first frame painted %d skeleton pixels", n)
	}
	// The doc still lands (well inside the window): the editor face and
	// the file's text follow.
	deadline := time.Now().Add(slowWait(3 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		tab.mu.Lock()
		ft := tab.activeFileTab()
		landed := ft != nil && ft.ed != nil && ft.ed.Buffer.String() != ""
		tab.mu.Unlock()
		if landed && tr.HasText("Code editor") {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("the opened file's editor never landed")
}

// TestDocSkeletonWaitsOutTheWindow pins the grace clock itself: a fresh
// miss holds the skeleton, and a wait past the window earns it.
func TestDocSkeletonWaitsOutTheWindow(t *testing.T) {
	_, tab, _ := openTabFlow(t)
	key := files.Key("head", "some/path.go")
	if app.docSkeletonDue(tab, key) {
		t.Fatal("a fresh miss was already due")
	}
	tab.mu.Lock()
	tab.docWaitSince = time.Now().Add(-docSkeletonDelay - time.Millisecond)
	tab.mu.Unlock()
	if !app.docSkeletonDue(tab, key) {
		t.Fatal("a wait past the window was not due")
	}
	tab.mu.Lock()
	tab.clearDocWait()
	tab.mu.Unlock()
}

// TestMissingFileBannerNamesThePathOnce pins the read failure's copy:
// the banner names the file once and the detail names the side that
// missed it. The detail used to repeat the path the banner already had.
func TestMissingFileBannerNamesThePathOnce(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "ghost/missing.txt")
	deadline := time.Now().Add(slowWait(3 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		msg := app.errMsg()
		if msg == "" {
			continue
		}
		if n := strings.Count(msg, "ghost/missing.txt"); n != 1 {
			t.Fatalf("the banner names the path %d times: %q", n, msg)
		}
		if !strings.Contains(msg, "not a file in the HEAD tree") {
			t.Fatalf("the banner lost the side that missed it: %q", msg)
		}
		return
	}
	t.Fatal("the missing file never raised a banner")
}

func TestMarkdownPreviewSurvivesStatusRefresh(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 8)
	// The preview is the user's verb; open it, then close the source so
	// the rendered face stands alone.
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 8)
	if err := tr.Click("Close book.md"); err != nil {
		t.Fatalf("close source: %v", err)
	}
	pump(tr, 8)
	tab.mu.Lock()
	previewOnly := len(tab.openFiles) == 1 && tab.openFiles[0].kind == filePreview
	tab.mu.Unlock()
	if !previewOnly {
		t.Fatalf("the source tab did not close cleanly")
	}
	// Every landed status marks the worktree doc stale; the visible text
	// must survive each refresh, including the frame that starts the read.
	for i := range 10 {
		tab.loadStatus()
		for j := range 4 {
			tr.Frame()
			time.Sleep(15 * time.Millisecond)
			if !tr.HasText("the docs tree") {
				t.Fatalf("status refresh %d blanked the preview on frame %d", i, j)
			}
		}
	}
	// The refreshes actually reached the reader and left no stale marker.
	deadline := time.Now().Add(slowWait(3 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		stale := tab.readerStale
		tab.mu.Unlock()
		if !stale {
			return
		}
		tr.Frame()
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("the stale reader doc never re-landed")
}

// TestPreviewRefreshDoesNotRebuild pins the preview's region repaint: a
// status landing marks the worktree doc stale and kicks its reload, which
// repaints the preview through paneVer — so the page (rail, status bar,
// terminal) stands instead of remaking.
func TestPreviewRefreshDoesNotRebuild(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 8)
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 8)
	if err := tr.Click("Close book.md"); err != nil {
		t.Fatalf("close source: %v", err)
	}
	pump(tr, 8)
	tab.mu.Lock()
	previewOnly := len(tab.openFiles) == 1 && tab.openFiles[0].kind == filePreview
	tab.mu.Unlock()
	if !previewOnly {
		t.Fatalf("the source tab did not close cleanly")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		loaded, has := tab.historyStates()
		if loaded && has && tab.statusLoadedNow() && !tab.readerStaleNow() {
			break
		}
	}
	pump(tr, 3)
	ver := app.ver.Peek()
	tab.loadStatus()
	for time.Now().Before(deadline) && tab.readerStaleNow() {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a preview refresh rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("the docs tree") {
		t.Fatalf("the preview blanked on the refresh: %v", tr.Texts())
	}
}

// TestPaneLandingParkedWithThePressArrival pins the frame the hold
// waits for: a landing posted just before the press's first frame is
// drawn still repaints only after the release. The post-time press state
// is stale here, so the verdict must wait for the frame's Draw.
func TestPaneLandingParkedWithThePressArrival(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 8)
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 8)
	r, ok := tr.Find("the docs tree")
	if !ok {
		t.Fatalf("the preview never showed: %v", tr.Texts())
	}
	before := tab.paneVer.Peek()
	// The landing is posted, then the press's first frame drains it: the
	// post runs before that frame draws the press.
	tab.publishPane()
	tr.PressButton(r.Center(), 0, 1)
	pump(tr, 3)
	if got := tab.paneVer.Peek(); got != before {
		t.Fatalf("the landing repainted under the press (%d -> %d)", before, got)
	}
	tr.ReleaseButton(r.Center(), 0)
	pump(tr, 3)
	if got := tab.paneVer.Peek(); got == before {
		t.Fatal("the parked landing never landed after the release")
	}
}

// TestPaneLandingWaitsForTheRelease pins the press gate: a preview/diff
// landing that arrives while the pointer is down bumps paneVer on the
// release, not under the pointer, whose Dynamic remount would take the
// element hearing it (a diff gutter button, a preview selection).
func TestPaneLandingWaitsForTheRelease(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 8)
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 8)
	r, ok := tr.Find("the docs tree")
	if !ok {
		t.Fatalf("the preview never showed: %v", tr.Texts())
	}
	// A press in the preview holds the pointer down across the frames.
	tr.PressButton(r.Center(), 0, 1)
	pump(tr, 1)
	before := tab.paneVer.Peek()
	tab.publishPane()
	pump(tr, 2)
	if got := tab.paneVer.Peek(); got != before {
		t.Fatalf("a pane landing bumped paneVer under the pointer (%d -> %d)", before, got)
	}
	if !tab.paneHeld {
		t.Fatal("the pane landing was not parked while the pointer was down")
	}
	tr.ReleaseButton(r.Center(), 0)
	pump(tr, 3)
	if got := tab.paneVer.Peek(); got == before {
		t.Fatal("the parked pane landing never landed after the release")
	}
}
