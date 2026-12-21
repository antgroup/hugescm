package serow

// loaders.go is the tab's refresh coordinator: one call re-runs the
// loaders a HEAD move invalidates.

import "sync"

// refreshAll runs this tab's loaders. The reads are independent: run
// them together so a big repository's refresh waits for the slowest,
// not their sum.
func (t *workspaceTab) refreshAll() {
	t.clearTreeCaches()
	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); t.loadStatus() }()
	go func() { defer wg.Done(); t.loadHistory() }()
	go func() { defer wg.Done(); t.loadStashes(true) }()
	// HEAD may have moved (checkout, commit, undo) — the upstream
	// drift rides the same refresh, or the arrows would lie.
	go func() { defer wg.Done(); t.loadSync() }()
	wg.Wait()
	// The merge state reads status too; it runs after the status landing
	// so zeta never sees two status walks at once.
	t.loadMergeState()
	// Dropping the tree caches makes the page re-aim its readers and the
	// tree index; the rebuild is what asks for them again.
	t.app.invalidate()
}
