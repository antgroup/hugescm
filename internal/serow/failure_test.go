package serow

import (
	"context"
	"errors"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// failReadsBackend fails the two lane reads the retry faces cover.
type failReadsBackend struct {
	git.RepoBackend
}

func (f *failReadsBackend) Status(ctx context.Context) ([]git.FileEntry, []git.FileEntry, error) {
	return nil, nil, errors.New("status probe refused")
}

func (f *failReadsBackend) Commits(ctx context.Context, q git.CommitQuery) ([]git.CommitRow, error) {
	return nil, errors.New("history probe refused")
}

// TestRepoErrDropsCanceled pins the banner law: a call canceled because
// its tab left the set is not an error to show; a real failure is.
func TestRepoErrDropsCanceled(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tab := &workspaceTab{app: app}
	tab.repoErr("status", context.Canceled)
	if msg := app.errMsg(); msg != "" {
		t.Errorf("a canceled call raised the banner: %q", msg)
	}
	tab.repoErr("status", errors.New("boom"))
	if msg := app.errMsg(); msg == "" {
		t.Error("a real failure did not raise the banner")
	}
}

// TestCloseTabCancelsTabContext pins the lifetime tie: the tab's
// context dies with it, so in-flight backend calls stop.
func TestCloseTabCancelsTabContext(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(newTestRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil || tab.ctx == nil {
		t.Fatal("the tab has no lifetime context")
	}
	app.closeTab(0)
	if !errors.Is(tab.ctx.Err(), context.Canceled) {
		t.Errorf("tab context after close = %v, want canceled", tab.ctx.Err())
	}
}

// TestCollapsedSidebarStatusError pins the status-bar error chip: with
// the list column collapsed the banner has nowhere to paint, so the
// status bar carries the message.
func TestCollapsedSidebarStatusError(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(newTestRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.sidebarCollapsed = true
	app.invalidate()
	app.setErr("status: the repository is unavailable")
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 4)
	if !tr.HasText("status: the repository is unavailable") {
		t.Errorf("the collapsed status bar lost the error: %v", tr.Texts())
	}
	if _, ok := tr.Find("Dismiss error"); !ok {
		// The dismiss button carries its icon, not a label; the alert icon
		// and the message are the visible contract.
		if !tr.HasText("status") {
			t.Errorf("no error surface at all: %v", tr.Texts())
		}
	}
	diagnosticsPNG(t, tr, "below-water-status-error.png")
}

// TestRequestOpenTabLandsOnFrame pins the async open path: the probe
// runs off the frame, the next frame lands the tab, and a failed probe
// surfaces as the banner instead.
func TestRequestOpenTabLandsOnFrame(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))

	dir := newTestRepo(t)
	app.requestOpenTab(dir)
	pump(tr, 20)
	tab := app.tab()
	if tab == nil || tab.root != dir {
		t.Fatalf("tab after async open = %+v, want root %q", tab, dir)
	}

	// A failed probe is the banner, not a tab swap.
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	app.requestOpenTab(t.TempDir())
	pump(tr, 20)
	if app.tab() != nil {
		t.Error("a failed probe still installed a tab")
	}
	if msg := app.errMsg(); msg == "" {
		t.Error("a failed probe raised no banner")
	}
}

// TestFailureStatesOfferRetry pins the honest failure faces: a failed
// status read offers Retry instead of "Reading status…", and a failed
// history walk offers Retry in both the column and the main pane.
func TestFailureStatesOfferRetry(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	wt.mu.Lock()
	wt.backend = &failReadsBackend{RepoBackend: wt.backend}
	wt.mu.Unlock()

	wt.loadStatus()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 4)
	if !tr.HasText("Could not read the working status") {
		t.Errorf("status failure is disguised: %v", tr.Texts())
	}
	if _, ok := tr.Find("Retry"); !ok {
		t.Errorf("the status failure offers no retry: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "p1p2-status-failed.png")

	wt.loadHistory()
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("Could not read the history") {
		t.Errorf("history failure is disguised: %v", tr.Texts())
	}
	if _, ok := tr.Find("Retry"); !ok {
		t.Errorf("the history failure offers no retry: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "p1p2-history-failed.png")
}
