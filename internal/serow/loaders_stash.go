package serow

// loaders_stash.go holds the stash list and patch loaders and their
// snapshots.

import (
	"fmt"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// loadStashes refreshes the stash list and re-clamps the pick; quiet
// sources degrade silently.
func (t *workspaceTab) loadStashes(quiet ...bool) {
	isQuiet := len(quiet) > 0 && quiet[0]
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
	rows, err := b.Stashes(ctx)
	cancel()
	if err != nil {
		if !isQuiet {
			t.repoErr("stashes", err)
		}
		return
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	wasEmpty := len(t.stashes) == 0
	t.stashes = rows
	// A fresh listing re-arms a failed read once; a later frame cannot
	// retry it on its own.
	t.stashFailed = ""
	// The pick survives only while its stash does, matched by content id.
	found := false
	if t.selStashID != "" {
		for _, s := range rows {
			// Content id first; the stash@{n} form is what older sessions
			// wrote.
			if s.HashHex == t.selStashID || fmt.Sprintf("stash@{%d}", s.Index) == t.selStashID {
				found, t.selStash = true, s.Index
				break
			}
		}
	}
	droppedPick := !found && t.selStashID != ""
	if !found {
		t.selStash, t.selStashID, t.stashKey = -1, "", ""
	}
	nowEmpty := len(rows) == 0
	t.mu.Unlock()
	t.publishStashes()
	// Only a face change needs the page remade: the empty note turning
	// into the list (or back), or the detail card losing its pick. A
	// quiet refresh republishes the rows through their signal, and an
	// empty open is already the empty face.
	if wasEmpty != nowEmpty || droppedPick {
		t.invalidate()
	}
}

// publishStashes moves a landed listing into the list's signal, so a
// quiet refresh updates the rows without remaking the page.
func (t *workspaceTab) publishStashes() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.mu.Lock()
		rows := append([]git.StashRow(nil), t.stashes...)
		t.mu.Unlock()
		if t.stashesOut != nil {
			t.stashesOut.Set(rows)
		}
		if t.stashCountOut != nil {
			t.stashCountOut.Set(len(rows))
		}
	})
}

// stashFilesSnapshot hands the pane the landed stash's per-file slices.
func (t *workspaceTab) stashFilesSnapshot() []*git.StashFileDiff {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashFiles
}

// stashCountsSnapshot hands the title row the hunk-line ± totals.
func (t *workspaceTab) stashCountsSnapshot() (adds, dels int) {
	if t == nil {
		return 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashAdds, t.stashDels
}

// stashDiffMeta reads the landed stash diff's key.
func (t *workspaceTab) stashDiffMeta() (key string) {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashKey
}

// loadStashDiff lands stash@{i}'s patch split into per-file slices.
func (t *workspaceTab) loadStashDiff(i int) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil {
		t.mu.Unlock()
		return
	}
	key := fmt.Sprintf("stash@{%d}", i)
	if t.stashBusy != "" || t.stashKey == key {
		t.mu.Unlock()
		return
	}
	// The read is aimed: clear a past failure so the skeleton, not the
	// failure note, covers the wait.
	t.stashBusy, t.stashFailed = key, ""
	t.mu.Unlock()
	defer t.invalidate()
	ctx, cancel := t.readCtx()
	defer cancel()

	text, err := b.StashDiff(ctx, i)
	t.mu.Lock()
	t.stashBusy = ""
	if err != nil {
		// Latch the failure: wants re-aim every frame, and a retry storm
		// would ride the render loop.
		t.stashFailed = key
		t.mu.Unlock()
		t.repoErr("stash diff "+key, err)
		return
	}
	if t.closed.Load() {
		return
	}
	files, adds, dels, perr := git.ParseStashPatch(text)
	if perr != nil {
		t.stashFailed = key
		t.mu.Unlock()
		t.setErr("stash diff %s: %v", key, perr)
		return
	}
	t.stashFiles, t.stashAdds, t.stashDels, t.stashKey = files, adds, dels, key
	t.mu.Unlock()
}

// pickedStash is the UI thread's read of the pane's pick. An empty pick
// auto-reposes on the newest stash, the way History and Graph converge
// on HEAD's tip; the list's own order puts stash@{0} there.
func (t *workspaceTab) pickedStash() int {
	if t == nil {
		return -1
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.selStash < 0 {
		if len(t.stashes) == 0 {
			return -1
		}
		return t.stashes[0].Index
	}
	return t.selStash
}

// wantStashDiff keeps the landed stash diff aimed at the pick.
func (a *App) wantStashDiff(t *workspaceTab) {
	i := t.pickedStash()
	if i < 0 || t.stashBusyNow() {
		return
	}
	want := fmt.Sprintf("stash@{%d}", i)
	if t.stashDiffMeta() == want || t.stashFailedNow() == want {
		// A failed read waits for a new pick or a refresh, not the next
		// frame.
		return
	}
	go t.loadStashDiff(i)
}

func (t *workspaceTab) stashesSnapshot() []git.StashRow {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashes
}

func (t *workspaceTab) stashBusyNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashBusy != ""
}

// stashFailedNow names the stash key whose read failed, if any.
func (t *workspaceTab) stashFailedNow() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stashFailed
}
