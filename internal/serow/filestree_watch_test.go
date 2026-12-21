package serow

// filestree_watch_test.go drives the repository watcher through the UI:
// an external file appears in the tree and its status, and an external
// git add reaches the staged snapshot.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// TestWatcherRefreshesTree checks the debounced refresh end to end.
func TestWatcherRefreshesTree(t *testing.T) {
	watchEnabled = true
	t.Cleanup(func() { watchEnabled = false })
	tr, tab, _, dir := openFilesFlow(t)
	pump(tr, 8)
	waitTreeListing(t, tr, tab, "")

	// An external file lands in the tree without a manual refresh.
	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		if ix := tab.treeIndexNow(); ix != nil && ix.Has("fresh.txt") {
			break
		}
		pump(tr, 2)
	}
	if ix := tab.treeIndexNow(); ix == nil || !ix.Has("fresh.txt") {
		t.Fatalf("the external file never reached the tree")
	}
	// The status reload rides the same debounced batch but lands on its
	// own goroutine; poll rather than read the instant the tree rebuilds.
	deadline = time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) && !hasPath(tab.unstagedSnapshot(), "fresh.txt") {
		pump(tr, 2)
	}
	if !hasPath(tab.unstagedSnapshot(), "fresh.txt") {
		t.Fatalf("the status never listed fresh.txt: %+v", tab.unstagedSnapshot())
	}

	// An external git add reaches the staged snapshot.
	gitRun(t, dir, "add", "fresh.txt")
	deadline = time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		if hasPath(tab.stagedSnapshot(), "fresh.txt") {
			break
		}
		pump(tr, 2)
	}
	if !hasPath(tab.stagedSnapshot(), "fresh.txt") {
		t.Fatalf("the external add never reached the staged snapshot")
	}
}

// treeIndexNow reads the built worktree index.
func (t *workspaceTab) treeIndexNow() *worktree.Index {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.treeIndex
}

// TestWatcherGitAddDoesNotLoop pins the watcher's CHMOD loop fix: one
// external git add may reload History once, never every debounce forever.
func TestWatcherGitAddDoesNotLoop(t *testing.T) {
	watchEnabled = true
	t.Cleanup(func() { watchEnabled = false })
	tr, tab, _, dir := openFilesFlow(t)
	tab.viewSel = viewHistory
	app.invalidate()
	pump(tr, 10)
	tab.mu.Lock()
	g0 := tab.historyGen
	tab.mu.Unlock()
	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "fresh.txt")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		g := tab.historyGen
		tab.mu.Unlock()
		if g > g0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the git add never reloaded History")
		}
		pump(tr, 2)
	}
	// A self-waking watcher reloads every ~350ms; one more beat proves it not.
	time.Sleep(1200 * time.Millisecond)
	for range 8 {
		pump(tr, 2)
	}
	tab.mu.Lock()
	g1 := tab.historyGen
	tab.mu.Unlock()
	if g1-g0 > 2 {
		t.Fatalf("one git add reloaded History %d times: watcher self-woke", g1-g0)
	}
}
