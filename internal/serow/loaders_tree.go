package serow

// loaders_tree.go holds the Files view's working-tree index and HEAD probe.

import (
	"context"
	"errors"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// ---- Files view: the working-tree index ----

// clearTreeCaches drops the Files view's runtime caches after HEAD moves.
func (t *workspaceTab) clearTreeCaches() {
	t.mu.Lock()
	t.clearTreeDocs()
	// Keep the landed head while the re-probe runs: dropping it blanked the
	// editor to a skeleton and removed the blame inlay on every refresh.
	t.treeHeadStale, t.treeHeadTried, t.treeHeadBusy = true, false, false
	t.treeHeadFailed = false
	// A pending watcher rebuild is spent by this one.
	t.watchPaths = false
	// The file-history lane dies with the caches too.
	t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen, t.fileHistFailed = "", "", false, false
	t.fileHistRows, t.fileHistKey, t.fileHistBusyKey = nil, "", ""
	t.fileHistPatch, t.fileHistPatchBusy, t.fileHistPatchKey = nil, "", ""
	t.mu.Unlock()
}

// treeListing hands the pane one directory's cache state.
func (t *workspaceTab) treeListing(dir string) (rows []git.TreeEntry, loaded, busy, failed bool) {
	if t == nil {
		return nil, false, false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cachedListing(dir)
}

// ensureTreeIndex builds the working-tree index once and shares it.
// The walk is serialized off the tab lock; a refresh that lands while
// it runs bumps the generation, so the stale walk is not stored.
// Callers run it from their own goroutine.
func (t *workspaceTab) ensureTreeIndex() (*worktree.Index, error) {
	t.mu.Lock()
	ix := t.treeIndex
	t.mu.Unlock()
	if ix != nil {
		return ix, nil
	}
	t.treeIndexBuild.Lock()
	defer t.treeIndexBuild.Unlock()
	t.mu.Lock()
	ix, gen := t.treeIndex, t.treeIndexGen
	t.mu.Unlock()
	if ix != nil {
		return ix, nil
	}
	if t.closed.Load() {
		return nil, context.Canceled
	}
	if t.root == "" {
		return nil, errors.New("no repository to read")
	}
	ix, err := worktree.Build(t.root)
	if ix != nil {
		t.mu.Lock()
		if t.treeIndexGen == gen {
			t.treeIndex = ix
			t.treeIndexErr = err != nil
		}
		t.mu.Unlock()
	}
	return ix, err
}

// wantTreeDir asks for the working-tree index. The old per-directory
// signature stays: every open directory's listing now comes from the
// one walk, so the argument no longer selects anything.
func (a *App) wantTreeDir(t *workspaceTab, _ string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.treeIndex != nil || t.treeIndexBusy {
		t.mu.Unlock()
		return
	}
	// A failed walk stands down while its banner shows.
	if t.treeIndexErr && a.errMsg() != "" {
		t.mu.Unlock()
		return
	}
	if t.root == "" || t.closed.Load() {
		t.mu.Unlock()
		return
	}
	t.treeIndexBusy = true
	t.mu.Unlock()
	go t.loadTreeIndex()
}

// loadTreeIndex runs the walk and lands its answer.
func (t *workspaceTab) loadTreeIndex() {
	if t.closed.Load() {
		return
	}
	_, err := t.ensureTreeIndex()
	if t.closed.Load() {
		return
	}
	defer t.invalidate()
	t.mu.Lock()
	t.treeIndexBusy = false
	if err != nil {
		t.treeIndexErr = true
	}
	t.mu.Unlock()
	if err != nil && !errors.Is(err, context.Canceled) {
		t.repoErr("files", err)
	}
}

// treeHeadState hands the UI thread the head probe's answer.
func (t *workspaceTab) treeHeadState() (head string, unborn, busy bool) {
	if t == nil {
		return "", false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.treeHead, t.treeHeadUnborn, t.treeHeadBusy
}

// wantTreeHead aims TreeHead for the reader's doc key.
func (a *App) wantTreeHead(t *workspaceTab) {
	if t == nil {
		return
	}
	t.mu.Lock()
	head, unborn, busy := t.treeHead, t.treeHeadUnborn, t.treeHeadBusy
	stale := t.treeHeadStale
	if (head != "" || unborn) && !stale {
		t.mu.Unlock()
		return
	}
	if busy {
		t.mu.Unlock()
		return
	}
	// A failed probe parks until the banner is dismissed.
	if t.treeHeadFailed && a.errMsg() == "" {
		t.treeHeadFailed, t.treeHeadTried = false, false
	}
	if t.treeHeadTried && !stale {
		t.mu.Unlock()
		return
	}
	if t.backend == nil {
		t.mu.Unlock()
		return
	}
	t.treeHeadBusy = true
	t.mu.Unlock()
	go t.loadTreeHead()
}

func (t *workspaceTab) loadTreeHead() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}

	ctx, cancel := t.readCtx()
	head, err := b.TreeHead(ctx)
	cancel()
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	old, oldUnborn, oldFailed := t.treeHead, t.treeHeadUnborn, t.treeHeadFailed
	t.treeHeadBusy, t.treeHeadTried, t.treeHeadStale = false, true, false
	switch {
	case err == nil:
		t.treeHead, t.treeHeadUnborn = head, false
		if old != "" && old != head {
			// A real HEAD move: the docs read under the old head are stale.
			t.clearForHeadMove()
		}
	case git.ErrorsIsUnborn(err):
		t.treeHead, t.treeHeadUnborn = "", true
		if old != "" {
			t.clearForHeadMove()
		}
	default:
		// Park the reader on its failed note.
		t.treeHeadFailed = true
		t.repoErr("files", err)
	}
	changed := old != t.treeHead || oldUnborn != t.treeHeadUnborn || oldFailed != t.treeHeadFailed
	t.mu.Unlock()
	// A stale re-probe that finds the same head changed no face; the
	// watcher or file op that asked for it already refreshed the page.
	if changed {
		t.invalidate()
	}
}

// treeHeadFailedNow is the pane's read of the failed-probe mark.
func (t *workspaceTab) treeHeadFailedNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.treeHeadFailed
}
