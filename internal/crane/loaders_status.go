package crane

// loaders_status.go holds the working set's status loader and its
// snapshots.

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
)

// pathStatusBackend is the optional path-scoped status read: a backend
// that implements it lets the watcher merge only the paths it touched.
type pathStatusBackend interface {
	StatusPaths(ctx context.Context, paths []string) (staged, unstaged []git.FileEntry, err error)
}

// statusBusyDelay keeps a fast status read from flashing its progress row:
// the cancel affordance appears only once the read is really slow.
const statusBusyDelay = 300 * time.Millisecond

// beginStatus claims the tab's one status slot. A request while a read is
// in flight coalesces into statusAgain.
func (t *workspaceTab) beginStatus() (git.RepoBackend, context.Context, context.CancelFunc, bool) {
	if t.closed.Load() {
		return nil, nil, nil, false
	}
	t.mu.Lock()
	b := t.backend
	if b == nil {
		t.mu.Unlock()
		return nil, nil, nil, false
	}
	if t.statusBusy {
		t.statusAgain = true
		t.mu.Unlock()
		return nil, nil, nil, false
	}
	ctx, cancel := t.readCtx()
	t.statusBusy, t.statusFailed = true, false
	t.statusCancel = cancel
	t.statusStarted = time.Now()
	t.mu.Unlock()
	// A slow read wakes the frame that reveals its progress row.
	if a := t.app; a != nil {
		time.AfterFunc(statusBusyDelay, func() {
			t.mu.Lock()
			busy := t.statusBusy
			t.mu.Unlock()
			if busy {
				a.invalidate()
			}
		})
	}
	return b, ctx, cancel, true
}

// landStatus writes a landed answer (full when paths is nil) and releases
// the slot. It returns statusAgain so the caller can converge.
func (t *workspaceTab) landStatus(cancel context.CancelFunc, st, un []git.FileEntry, paths []string) (again bool) {
	cancel()
	if t.closed.Load() {
		return false
	}
	if paths == nil {
		for _, sec := range [][]git.FileEntry{st, un} {
			sort.Slice(sec, func(i, j int) bool { return sec[i].Path < sec[j].Path })
		}
	}
	t.mu.Lock()
	if paths == nil {
		// The comparison sides follow a side that vanished with this
		// refresh, so keep the snapshot it vanished from.
		if t.statusLoaded {
			t.prevStaged, t.prevUnstaged = t.staged, t.unstaged
		}
		t.staged, t.unstaged = st, un
	} else {
		t.staged = mergeStatusPathRows(t.staged, st, paths)
		t.unstaged = mergeStatusPathRows(t.unstaged, un, paths)
	}
	t.statusBusy, t.statusCancel = false, nil
	t.statusStarted = time.Time{}
	t.statusGen++
	t.statusLoaded, t.statusFailed = true, false
	again = t.statusAgain
	t.statusAgain = false
	// A landed status may carry fresh worktree text, so drop the cached
	// reader doc.
	t.forgetWorktreeDoc()
	t.mu.Unlock()
	t.invalidate()
	return again
}

// dropStatus releases the slot after a cancellation or a fallback; the
// previous snapshot stands and no failure face appears.
func (t *workspaceTab) dropStatus(cancel context.CancelFunc) (again bool) {
	cancel()
	if t.closed.Load() {
		return false
	}
	t.mu.Lock()
	t.statusBusy, t.statusCancel = false, nil
	t.statusStarted = time.Time{}
	again = t.statusAgain
	t.statusAgain = false
	t.mu.Unlock()
	t.invalidate()
	return again
}

// failStatus releases the slot with the failure face (a user cancel never
// reaches here).
func (t *workspaceTab) failStatus(cancel context.CancelFunc, err error) (again bool) {
	cancel()
	if t.closed.Load() {
		return false
	}
	t.mu.Lock()
	t.statusBusy, t.statusCancel = false, nil
	t.statusStarted = time.Time{}
	t.statusFailed = true
	again = t.statusAgain
	t.statusAgain = false
	t.mu.Unlock()
	t.repoErr("status", err)
	t.invalidate()
	return again
}

// cancelStatus cancels the in-flight read; the loader keeps the last
// snapshot and shows no failure.
func (t *workspaceTab) cancelStatus() {
	if t == nil {
		return
	}
	t.mu.Lock()
	c := t.statusCancel
	t.statusCancel = nil
	t.statusAgain = false
	t.mu.Unlock()
	if c != nil {
		c()
	}
}

// loadStatus refreshes both sidebar sections.
func (t *workspaceTab) loadStatus() {
	b, ctx, cancel, ok := t.beginStatus()
	if !ok {
		return
	}
	t.invalidate()
	st, un, err := b.Status(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			if again := t.dropStatus(cancel); again {
				t.loadStatus()
			}
			return
		}
		if again := t.failStatus(cancel, err); again {
			t.loadStatus()
		}
		return
	}
	again := t.landStatus(cancel, st, un, nil)
	t.refreshBranch()
	if again {
		t.loadStatus()
	}
}

// loadStatusPaths refreshes only the watcher's touched paths, merging the
// answer into the snapshot. A backend without path status (or a failed
// pathspec read) falls back to the full scan.
func (t *workspaceTab) loadStatusPaths(paths []string) {
	if len(paths) == 0 {
		t.loadStatus()
		return
	}
	b, ctx, cancel, ok := t.beginStatus()
	if !ok {
		return
	}
	ps, ok := b.(pathStatusBackend)
	if !ok {
		if again := t.dropStatus(cancel); again {
			t.loadStatus()
			return
		}
		t.loadStatus()
		return
	}
	t.invalidate()
	st, un, err := ps.StatusPaths(ctx, paths)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			if again := t.dropStatus(cancel); again {
				t.loadStatus()
			}
			return
		}
		// Pathspec reads can fail on odd names; the full scan is the
		// authority, so retry through it.
		if again := t.dropStatus(cancel); again {
			t.loadStatus()
			return
		}
		t.loadStatus()
		return
	}
	if again := t.landStatus(cancel, st, un, paths); again {
		t.loadStatus()
	}
}

// mergeStatusPathRows replaces the rows a path batch touched. Exact paths,
// rename origins and everything under a touched directory leave first; the
// fresh rows then win any duplicate path.
func mergeStatusPathRows(old, fresh []git.FileEntry, paths []string) []git.FileEntry {
	freshHas := make(map[string]bool, len(fresh)*2)
	for _, e := range fresh {
		freshHas[e.Path] = true
		if e.Orig != "" {
			freshHas[e.Orig] = true
		}
	}
	out := make([]git.FileEntry, 0, len(old)+len(fresh))
	for _, e := range old {
		if statusPathTouched(e, paths) || freshHas[e.Path] || freshHas[e.Orig] {
			continue
		}
		out = append(out, e)
	}
	out = append(out, fresh...)
	seen := make(map[string]bool, len(out))
	dedup := out[:0]
	for _, e := range out {
		if seen[e.Path] {
			continue
		}
		seen[e.Path] = true
		dedup = append(dedup, e)
	}
	sort.Slice(dedup, func(i, j int) bool { return dedup[i].Path < dedup[j].Path })
	return dedup
}

// statusPathTouched reports whether an existing row belongs to a touched
// path, a touched path's subtree, or a touched rename origin.
func statusPathTouched(e git.FileEntry, paths []string) bool {
	for _, p := range paths {
		if e.Path == p || e.Orig == p || strings.HasPrefix(e.Path, p+"/") {
			return true
		}
	}
	return false
}

func hasPath(entries []git.FileEntry, path string) bool {
	for _, e := range entries {
		if e.Path == path {
			return true
		}
	}
	return false
}

// incFlag returns a row's stable included-checkbox binding.
func (t *workspaceTab) incFlag(path string, included bool) *bool {
	if t.incFlags == nil {
		t.incFlags = map[string]*bool{}
	}
	p, ok := t.incFlags[path]
	if !ok {
		p = new(bool)
		t.incFlags[path] = p
	}
	*p = included
	return p
}

func (t *workspaceTab) stagedSnapshot() []git.FileEntry {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.staged
}

func (t *workspaceTab) unstagedSnapshot() []git.FileEntry {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unstaged
}

// prevStatusSnapshots returns the status before the last landing, nil
// before a second one.
func (t *workspaceTab) prevStatusSnapshots() (staged, unstaged []git.FileEntry) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.prevStaged, t.prevUnstaged
}

// statusGenNow returns the count of landed status snapshots.
func (t *workspaceTab) statusGenNow() uint64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusGen
}

// statusLoadedNow reports a landed status refresh, so the pane can tell
// "not read yet" from "the selection is gone".
func (t *workspaceTab) statusLoadedNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusLoaded
}

// statusBusyNow reports an in-flight status read, so the pane offers its
// in-place cancel.
func (t *workspaceTab) statusBusyNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	busy, started := t.statusBusy, t.statusStarted
	t.mu.Unlock()
	return busy && !started.IsZero() && time.Since(started) >= statusBusyDelay
}

// statusFailedNow reports a failed status read with no newer answer.
func (t *workspaceTab) statusFailedNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusFailed
}

// dropMissingSelection clears selections whose files left the status.
func (t *workspaceTab) dropMissingSelection(st, un []git.FileEntry) {
	if t == nil {
		return
	}
	t.pruneChangesSelection(st, un)
	picked := t.selFile
	if picked == "" {
		picked = t.selStaged
	}
	if picked == "" || hasPath(st, picked) || hasPath(un, picked) {
		return
	}
	t.selFile, t.pickedFile = "", ""
	t.selStaged, t.pickedStaged = "", ""
	t.mu.Lock()
	t.diff, t.diffFile, t.diffStaged = nil, "", false
	t.mu.Unlock()
	t.app.invalidate()
}

// pruneChangesSelection drops multi-row choices whose files left the
// working set, so a stale path never drives a batch verb.
func (t *workspaceTab) pruneChangesSelection(st, un []git.FileEntry) {
	if len(t.changesSel) == 0 {
		return
	}
	keep := make(map[string]struct{}, len(st)+len(un))
	for _, f := range files.MergeChanges(st, un) {
		keep[f.Path] = struct{}{}
	}
	for path := range t.changesSel {
		if _, ok := keep[path]; !ok {
			delete(t.changesSel, path)
		}
	}
	if _, ok := keep[t.changesAnchor]; !ok {
		t.changesAnchor = ""
	}
}
