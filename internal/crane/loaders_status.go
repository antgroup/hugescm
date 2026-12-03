package crane

// loaders_status.go holds the working set's status loader and its
// snapshots.

import "sort"

// loadStatus refreshes both sidebar sections.
func (t *workspaceTab) loadStatus() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil {
		t.mu.Unlock()
		return
	}
	if t.statusBusy {
		// A request that lands mid-read is coalesced rather than dropped:
		// the in-flight answer may predate the change that asked.
		t.statusAgain = true
		t.mu.Unlock()
		return
	}
	t.statusBusy, t.statusFailed = true, false
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.readCtx()
	st, un, err := b.Status(ctx)
	cancel()
	if err != nil {
		t.mu.Lock()
		t.statusBusy, t.statusFailed = false, true
		again := t.statusAgain
		t.statusAgain = false
		t.mu.Unlock()
		t.repoErr("status", err)
		t.invalidate()
		if again {
			t.loadStatus()
		}
		return
	}
	if t.closed.Load() {
		return
	}
	for _, sec := range [][]fileEntry{st, un} {
		sort.Slice(sec, func(i, j int) bool { return sec[i].Path < sec[j].Path })
	}
	t.mu.Lock()
	if t.statusLoaded {
		// The comparison sides follow a side that vanished with this
		// refresh, so keep the snapshot it vanished from.
		t.prevStaged, t.prevUnstaged = t.staged, t.unstaged
	}
	t.staged, t.unstaged, t.statusBusy = st, un, false
	t.statusGen++
	t.statusLoaded, t.statusFailed = true, false
	again := t.statusAgain
	t.statusAgain = false
	// A landed status may carry fresh worktree text, so drop the cached
	// reader doc.
	t.forgetWorktreeDoc()
	t.mu.Unlock()
	t.refreshBranch()
	t.invalidate()
	if again {
		t.loadStatus()
	}
}

func hasPath(entries []fileEntry, path string) bool {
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

func (t *workspaceTab) stagedSnapshot() []fileEntry {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.staged
}

func (t *workspaceTab) unstagedSnapshot() []fileEntry {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unstaged
}

// prevStatusSnapshots returns the status before the last landing, nil
// before a second one.
func (t *workspaceTab) prevStatusSnapshots() (staged, unstaged []fileEntry) {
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
func (t *workspaceTab) dropMissingSelection(st, un []fileEntry) {
	if t == nil {
		return
	}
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
