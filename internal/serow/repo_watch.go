package serow

// repo_watch.go joins the fsnotify watcher to the tab: its debounced
// batches set flags off-frame and watchTick lands them on the frame.

import (
	"github.com/antgroup/hugescm/internal/serow/watch"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// watchChangedCap bounds the paths one frame's status refresh will pass to
// the backend; past it a full scan is cheaper than the pathspec.
const watchChangedCap = 128

// watchEnabled keeps the watchers out of most UI tests; the app watches.
var watchEnabled = true

// startWatching follows the repository until the tab's context ends. A
// watcher that cannot start leaves the manual refresh as it was.
func (t *workspaceTab) startWatching() {
	if t == nil || !watchEnabled || t.root == "" || t.ctx == nil {
		return
	}
	root := t.root
	go watch.Run(t.ctx, root, worktree.IgnoredDirs(root), t.landWatchEvent)
}

// landWatchEvent records one debounced watcher batch off-frame and wakes
// a frame for watchTick to land it. A pure worktree batch must not remake
// the page: the status rows and tree marks follow their published signals,
// and remaking on every external write restarts hover animations and drops
// presses (a self-sustaining flicker when the batch repeats).
func (t *workspaceTab) landWatchEvent(ev watch.Event) {
	if t == nil || t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.watchWorktree = t.watchWorktree || ev.Worktree
	t.watchGitMeta = t.watchGitMeta || ev.GitMeta
	t.watchPaths = t.watchPaths || ev.Paths
	if ev.Worktree {
		if ev.Overflow {
			t.watchOverflow = true
			t.watchChanged = nil
		} else if !t.watchOverflow && len(ev.Changed) > 0 {
			t.watchChanged = append(t.watchChanged, ev.Changed...)
			if len(t.watchChanged) > watchChangedCap {
				t.watchOverflow = true
				t.watchChanged = nil
			}
		}
	}
	t.mu.Unlock()
	if a := t.app; a != nil {
		a.wake()
	}
}

// watchTick lands a debounced batch: the status reloads, git metadata
// also refreshes history, stashes and the upstream drift, and a worktree
// whose visible path set moved rebuilds the tree index. Dirty editor
// buffers survive; clearForHeadMove keeps them.
func (a *App) watchTick(t *workspaceTab) {
	if t == nil {
		return
	}
	t.mu.Lock()
	work, meta, paths := t.watchWorktree, t.watchGitMeta, t.watchPaths
	changed, overflow := t.watchChanged, t.watchOverflow
	t.watchWorktree, t.watchGitMeta, t.watchPaths = false, false, false
	t.watchChanged, t.watchOverflow = nil, false
	t.mu.Unlock()
	if debugLogWanted() && (work || meta || paths) {
		debugLog("watch tick: work=%v meta=%v paths=%v changed=%d overflow=%v",
			work, meta, paths, len(changed), overflow)
	}
	if paths {
		t.clearTreeCaches()
	}
	if work || meta {
		// A metadata move (index/HEAD) can change any row, so only a pure
		// worktree batch with a bounded path list goes incremental.
		if work && !meta && !overflow && len(changed) > 0 {
			go t.loadStatusPaths(changed)
		} else {
			go t.loadStatus()
		}
	}
	if meta {
		go t.loadHistory()
		go t.loadStashes(true)
		go t.loadSync()
	}
	// The Files tree repaints its marks from the status version signal, so a
	// pure worktree-text batch needs no page rebuild there either; a tree
	// structure change (paths) or a git-metadata move (meta) can move the
	// tree's own listings or root, so those still remake the page.
	if meta || paths {
		a.invalidate()
	}
}
