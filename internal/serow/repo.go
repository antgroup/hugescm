package serow

import (
	"context"
	"log"
	"sync"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/antgroup/hugescm/internal/serow/ui/diagnostics"
)

// ---- repository tabs ----

// openTab opens the repository at dir synchronously; one window holds
// one repository. Dirty editor buffers park the request behind the
// unsaved-edits dialog; unsavedTick runs the parked open once the
// dialog answers. This is the startup/test entry — the UI's click paths
// use requestOpenTab, which probes off the frame.
func (a *App) openTab(dir string) error {
	if t := a.tab(); t != nil && t.root != dir && a.unsavedGuard(unsavedOpen, dir) {
		return nil
	}
	b, err := git.OpenBackend(dir)
	if err != nil {
		return err
	}
	a.landOpenTab(b)
	return nil
}

// openLanding is the worker's probe result, drained on the next frame.
type openLanding struct {
	backend git.RepoBackend
	err     error
}

// requestOpenTab is the UI's open entry: the probe runs on a worker and
// the frame lands the answer (openLandingTick). While one probe is in
// flight further requests are dropped rather than queued.
func (a *App) requestOpenTab(dir string) {
	if t := a.tab(); t != nil && t.root != dir && a.unsavedGuard(unsavedOpen, dir) {
		return
	}
	a.requestOpenTabNow(dir)
}

// requestOpenTabNow is requestOpenTab's ungated body: the unsaved gate's
// parked action calls it after the dialog answered, so the same question
// is not asked twice.
func (a *App) requestOpenTabNow(dir string) {
	a.mu.Lock()
	if a.openBusy {
		a.mu.Unlock()
		return
	}
	a.openBusy = true
	a.mu.Unlock()
	a.invalidate()
	go func() {
		b, err := git.OpenBackend(dir)
		a.mu.Lock()
		a.openBusy = false
		a.openLanding = &openLanding{backend: b, err: err}
		a.mu.Unlock()
		a.wake()
	}()
}

// openLandingTick drains the worker's probe on the frame: a failure is
// the banner, a success replaces the window's tab.
func (a *App) openLandingTick() {
	a.mu.Lock()
	landing := a.openLanding
	a.openLanding = nil
	a.mu.Unlock()
	if landing == nil {
		return
	}
	if landing.err != nil {
		a.setErr("open: %v", landing.err)
		return
	}
	a.landOpenTab(landing.backend)
}

// landOpenTab installs an opened backend as the window's tab. The old
// tab leaves under the same lock; its context cancels immediately and
// its backend closes off the frame.
func (a *App) landOpenTab(b git.RepoBackend) {
	root := b.Root()
	if a.symbol.open.Peek() {
		a.symbolReset()
	}
	if a.search.open.Peek() {
		a.searchReset()
	}
	a.resetEditorLSP()
	a.diagForget()
	a.mu.Lock()
	if len(a.tabs) > 0 && a.tabs[0].root == root {
		a.active = 0
		if a.pendingViewSet {
			a.tabs[0].viewSel = a.pendingView
			a.pendingViewSet = false
		}
		a.mu.Unlock()
		go closeBackend(b) // the probe's copy
		a.invalidate()
		return
	}
	view := viewChanges
	if a.pendingViewSet {
		view = a.pendingView
		a.pendingViewSet = false
	}
	t := &workspaceTab{
		app:         a,
		root:        root,
		backend:     b,
		viewSel:     view,
		sidebarW:    sizes().List,
		activeFile:  -1, // no file tab holds the main area yet
		changesTree: true,
		openDone:    make(chan struct{}),
		// -1 = unset: the diagnostics panel picks Largest for a map and Checks
		// for a report without one.
		diagnosticsUI: diagnostics.NewState(),
	}
	t.initScrolls()
	t.ctx, t.cancel = context.WithCancel(context.Background())
	t.startWatching()
	if envCompat("SEROW_DEBUG_TAB", "CRANE_DEBUG_TAB") != "" {
		log.Printf("openTab: %q", root)
	}
	// The replace: the old tab leaves under the same lock.
	var old *workspaceTab
	if len(a.tabs) > 0 {
		old = a.tabs[0]
	}
	a.tabs = []*workspaceTab{t}
	a.active = 0
	a.recentRepos = touchRecent(a.recentRepos, root)
	a.mu.Unlock()
	oldRoot := ""
	if old != nil {
		oldRoot = old.root
	}
	a.switchWorkbenchTerminals(oldRoot, root)
	if old != nil {
		old.closed.Store(true) // in-flight loaders bow out quietly
		if old.cancel != nil {
			old.cancel() // and their backend calls stop
		}
		go closeBackend(old.backend)
	}
	a.invalidate()
	go func() {
		defer close(t.openDone)
		// The opening reads are independent; run them together so a big
		// repository's first frame waits for the slowest, not their sum.
		var wg sync.WaitGroup
		wg.Add(5)
		go func() { defer wg.Done(); t.loadStatus() }()
		go func() { defer wg.Done(); t.loadHistory() }()
		go func() { defer wg.Done(); t.loadStashes(true) }()    // the tab's own opening walk
		go func() { defer wg.Done(); t.loadSync() }()           // the status bar's upstream arrows land with the rest
		go func() { defer wg.Done(); t.loadCommitTemplate() }() // commit.template prefill
		wg.Wait()
		// After the status walk: a conflict left by a previous session
		// shows at once, and zeta's status never runs twice at once.
		t.loadMergeState()
	}()
}

// closeTab disposes the tab at i and closes its backend.
func (a *App) closeTab(i int) {
	a.mu.Lock()
	if i < 0 || i >= len(a.tabs) {
		a.mu.Unlock()
		return
	}
	t := a.tabs[i]
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	if a.active >= len(a.tabs) {
		a.active = len(a.tabs) - 1
	}
	if a.active < 0 {
		a.active = 0
	}
	a.recentRepos = touchRecent(a.recentRepos, t.root)
	a.mu.Unlock()
	if a.tab() == nil {
		a.switchWorkbenchTerminals(t.root, "")
	}
	t.closed.Store(true) // in-flight loaders bow out quietly
	if t.cancel != nil {
		t.cancel() // and their backend calls stop
	}
	go closeBackend(t.backend)
	a.invalidate()
}

func (a *App) repoRoot() string {
	if t := a.tab(); t != nil {
		return t.root
	}
	return ""
}

// openRepo is the tab set's entry alias.
func (a *App) openRepo(dir string) error { return a.openTab(dir) }

// closeRepo disposes the window's tabs and their backends.
func (a *App) closeRepo() {
	if a.symbol.open.Peek() {
		a.symbolReset()
	}
	if a.search.open.Peek() {
		a.searchReset()
	}
	a.resetEditorLSP()
	// Close this window's diagnostics document before dropping tabs. A
	// sibling window keeps the server process alive, so the document must
	// not stay pinned on a server whose window is gone.
	if len(a.hostWindows()) <= 1 {
		lsp.Close() // a language server outlives a tab only as long as the window
	} else {
		a.diagForget()
	}
	a.diagReset()
	a.mu.Lock()
	tabs := a.tabs
	a.tabs = nil
	a.mu.Unlock()
	for _, t := range tabs {
		t.closed.Store(true)
		if t.cancel != nil {
			t.cancel()
		}
		closeBackend(t.backend)
	}
}

// closeBackend disposes a backend. The tab is already gone, so a
// failure has no surface left — it goes to the log rather than nowhere.
func closeBackend(b git.RepoBackend) {
	if b == nil {
		return
	}
	if err := b.Close(); err != nil {
		log.Printf("close repository: %v", err)
	}
}

// touchRecent moves root to the front of the recent repositories.
func touchRecent(repos []string, root string) []string {
	if root == "" {
		return repos
	}
	out := make([]string, 0, len(repos)+1)
	out = append(out, root)
	for _, r := range repos {
		if r != root && len(out) < sessTopRepos {
			out = append(out, r)
		}
	}
	return out
}
