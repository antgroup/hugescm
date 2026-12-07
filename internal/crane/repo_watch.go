package crane

// repo_watch.go joins the fsnotify watcher to the tab: its debounced
// batches set flags off-frame and watchTick lands them on the frame.

import (
	"github.com/antgroup/hugescm/internal/crane/watch"
	"github.com/antgroup/hugescm/internal/crane/worktree"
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
	a := t.app
	go watch.Run(t.ctx, root, worktree.IgnoredDirs(root), func(ev watch.Event) {
		if t.closed.Load() {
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
		a.invalidate()
	})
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
	if work || meta || paths {
		a.invalidate()
	}
}
