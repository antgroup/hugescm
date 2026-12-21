package serow

// commandcenter_walk_test.go covers the Command Center's async file
// walk: its first-load row, and a cleared index refetching through the
// value rather than a page remount.

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// waitCCDone pumps until the walk concludes.
func waitCCDone(t *testing.T, tr *ui.Tester, wt *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if !tr.HasText("indexing…") {
			pump(tr, 2)
			return
		}
	}
	t.Fatalf("the Command Center's walk never concluded")
}

func TestCommandCenterIndexingRow(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.go": "a\n"})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	// An in-flight walk shows its honest indexing row.
	block := make(chan struct{})
	old := ccWalkFetch
	t.Cleanup(func() {
		close(block)
		ccWalkFetch = old
	})
	ccWalkFetch = func(ctx context.Context, tab *workspaceTab) ([]string, error) {
		select {
		case <-block:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.Key(ui.Ctrl, ui.KeyP)
	pump(tr, 4)
	if !tr.HasText("indexing…") {
		t.Errorf("the unfinished walk never showed its indexing row: %v", tr.Texts())
	}
}

// TestCommandCenterWalkDoesNotRebuild pins the async walk: a cleared
// tree index refetches the file list through the value, not through a
// page remount.
func TestCommandCenterWalkDoesNotRebuild(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"main.go":  "package main\n",
		"dir/b.go": "package dir\n",
	})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	var calls atomic.Int32
	old := ccWalkFetch
	t.Cleanup(func() { ccWalkFetch = old })
	ccWalkFetch = func(ctx context.Context, tab *workspaceTab) ([]string, error) {
		calls.Add(1)
		return old(ctx, tab)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.Key(ui.Ctrl, ui.KeyP)
	waitCCDone(t, tr, app.tab())
	if got := calls.Load(); got == 0 {
		t.Fatalf("the walk never fetched")
	}
	ver := app.ver.Peek()
	// A refresh drops the index and bumps its generation; the key signal
	// follows on the next frame, and the walk fetches again.
	app.tab().clearTreeCaches()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for calls.Load() < 2 && time.Now().Before(deadline) {
		pump(tr, 2)
		time.Sleep(10 * time.Millisecond)
	}
	if got := calls.Load(); got < 2 {
		t.Fatalf("the cleared index never refetched (calls %d)", got)
	}
	pump(tr, 2)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("the async walk rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("main.go") {
		t.Fatalf("the refetched walk lost its rows: %v", tr.Texts())
	}
}
