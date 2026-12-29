package serow

// loaders_status.go holds the working set's status loader and its
// snapshots.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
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
				// The progress row is a binding: no page rebuild once the
				// list is up. The first read's face is built, so it rebuilds.
				if t.statusLoadedNow() {
					t.publishStatus()
				} else {
					a.invalidate()
				}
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
			slices.SortFunc(sec, func(a, b git.FileEntry) int { return strings.Compare(a.Path, b.Path) })
		}
	}
	t.mu.Lock()
	wasLoaded := t.statusLoaded
	wasEmpty := len(t.staged) == 0 && len(t.unstaged) == 0
	wasStagedEmpty := len(t.staged) == 0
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
	// While an operation is in progress an external terminal may have
	// resolved paths; keep the banner's count honest. The extra read runs
	// only during a merge, never on the ordinary status path.
	mergeActive := t.merge.Active()
	nowEmpty := len(t.staged) == 0 && len(t.unstaged) == 0
	nowStagedEmpty := len(t.staged) == 0
	t.mu.Unlock()
	// A quiet refresh updates the list, counts and busy chip through
	// their bindings. Only a face change needs the page remade: the first
	// load, an empty set appearing or going, or the composer's stage gate.
	faceChange := !wasLoaded || wasEmpty != nowEmpty || wasStagedEmpty != nowStagedEmpty
	t.publishStatus()
	if mergeActive {
		t.loadMergeState()
	}
	if faceChange {
		t.invalidate()
	} else if t.app != nil {
		// Otherwise re-aim the shown diff at the new side here and kick the
		// reload, so the status refresh costs one remount (on the load's own
		// landing) instead of a stale rebuild followed by a fresh one. A
		// group diff's set follow is the one case a rebuild still owns.
		t.app.postUI(func() {
			if t.groupDiffNeedsRebuild() {
				t.app.invalidate()
				return
			}
			t.app.refollowActiveViewer(t)
			// A shown reader/preview faces a stale worktree doc: reload it
			// now and let its own landing repaint, same one-remount rule.
			if t.readerStaleNow() && t.readerFaceShown() {
				t.app.wantReader(t, t.selPath)
			}
		})
	}
	return again
}

// groupDiffNeedsRebuild reports whether a quiet status landing must remake
// the page because an open group diff's set moved: its cross-file side
// follow runs in the build. Everything else re-aims through wantDiff.
func (t *workspaceTab) groupDiffNeedsRebuild() bool {
	if t == nil {
		return false
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileDiff || !ft.group {
		return false
	}
	t.mu.Lock()
	prevSt := append([]git.FileEntry(nil), t.prevStaged...)
	prevUn := append([]git.FileEntry(nil), t.prevUnstaged...)
	st := append([]git.FileEntry(nil), t.staged...)
	un := append([]git.FileEntry(nil), t.unstaged...)
	t.mu.Unlock()
	return sidesDiffer(prevSt, prevUn, st, un)
}

// refollowActiveViewer re-aims the shown diff at the landing's side without
// remaking the page: an active file diff tab, or the Changes pane when no
// file tab owns the surface. It runs the same follow rule the build would,
// once per landing (the followGen guard), and lets wantDiff load the new
// side whose own landing repaints.
func (a *App) refollowActiveViewer(t *workspaceTab) {
	if t == nil {
		return
	}
	gen := t.statusGenNow()
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	prevSt, prevUn := t.prevStatusSnapshots()
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileDiff && !ft.group {
		path := diffPathOf(ft.path)
		if ft.followGen != gen {
			ft.diffMode = followDiffMode(prevSt, prevUn, staged, unstaged, path, ft.diffMode)
			ft.followGen = gen
		}
		a.wantDiff(t, path, ft.diffMode.resolve(hasPath(staged, path)))
		return
	}
	if t.activeFileTab() == nil && t.viewSel == viewChanges {
		path := t.selFile
		if path != "" && !hasPath(staged, path) && !hasPath(unstaged, path) {
			path = ""
		}
		mode := t.fallbackDiffMode(path, staged, unstaged)
		a.wantDiff(t, path, mode)
	}
}

// sidesDiffer reports whether the two snapshots name a different set of
// paths on either side.
func sidesDiffer(prevSt, prevUn, st, un []git.FileEntry) bool {
	if len(prevSt) != len(st) || len(prevUn) != len(un) {
		return true
	}
	for _, e := range prevSt {
		if !hasPath(st, e.Path) {
			return true
		}
	}
	for _, e := range prevUn {
		if !hasPath(un, e.Path) {
			return true
		}
	}
	return false
}

// publishStatus moves the landed working set into the Changes view's
// signals on the frame: merged rows, the staged/unstaged counts and the
// slow read's progress fact.
func (t *workspaceTab) publishStatus() {
	if t == nil || t.app == nil {
		return
	}
	t.mu.Lock()
	staged := append([]git.FileEntry(nil), t.staged...)
	unstaged := append([]git.FileEntry(nil), t.unstaged...)
	busy := t.statusBusy && !t.statusStarted.IsZero() && time.Since(t.statusStarted) >= statusBusyDelay
	t.mu.Unlock()
	rows := files.MergeChanges(staged, unstaged)
	counts := [2]int{len(staged), len(unstaged)}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.statusRowsOut.Set(rows)
		t.statusCountsOut.Set(counts)
		t.statusBusyOut.Set(busy)
		// The Files tree's marks follow every landing through a signal: the
		// rows repaint in place, never remaking the tree under a press.
		marks := newTreeMarks(staged, unstaged)
		t.treeMarksOut.Set(&marks)
	})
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
	loaded := t.statusLoadedNow()
	t.publishStatus()
	if !loaded {
		t.invalidate() // the first-load face carries the cancel verb
	}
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
	t.publishStatus()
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
	slices.SortFunc(dedup, func(a, b git.FileEntry) int { return strings.Compare(a.Path, b.Path) })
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

// findEntry binary-searches a status snapshot, which is sorted by path.
func findEntry(entries []git.FileEntry, path string) (git.FileEntry, bool) {
	i, ok := slices.BinarySearchFunc(entries, path, func(e git.FileEntry, target string) int {
		return strings.Compare(e.Path, target)
	})
	if !ok {
		return git.FileEntry{}, false
	}
	return entries[i], true
}

// hasPath reports whether path is in one side of the status snapshot.
func hasPath(entries []git.FileEntry, path string) bool {
	_, ok := findEntry(entries, path)
	return ok
}

// changeEntry folds one path's staged and unstaged rows into the merged
// shape without building the whole working set.
func changeEntry(staged, unstaged []git.FileEntry, path string) git.FileEntry {
	entry := git.FileEntry{Path: path}
	a, b := byte(' '), byte(' ')
	if st, ok := findEntry(staged, path); ok {
		a, entry.Orig = files.RawMark(st, 0), st.Orig
	}
	if un, ok := findEntry(unstaged, path); ok {
		b = files.RawMark(un, 1)
	}
	marks := [2]byte{a, b}
	entry.Marks = string(marks[:])
	return entry
}

// incFlag returns a row's stable included-checkbox signal.
func (t *workspaceTab) incFlag(path string, included bool) *ui.Signal[bool] {
	if t.incFlags == nil {
		t.incFlags = map[string]*ui.Signal[bool]{}
	}
	sig, ok := t.incFlags[path]
	if !ok {
		// The build owns this signal's value: it follows the status marks.
		sig = ui.NewSignal(included).OwnedWrite()
		t.incFlags[path] = sig
	}
	if sig.Peek() != included {
		sig.Set(included)
	}
	return sig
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

// statusFailedNow reports a failed status read with no newer answer.
func (t *workspaceTab) statusFailedNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusFailed
}

// pruneSelections drops choices whose rows left the working set or the
// tree. The frame runs it before the page builds, so the writes belong
// to a handler rather than a view body.
func (a *App) pruneSelections() {
	t := a.tab()
	if t == nil {
		return
	}
	// Before the first status lands a selection is still aimed, not stale:
	// pruning against empty snapshots would drop it.
	if t.statusLoadedNow() {
		t.dropMissingSelection(t.stagedSnapshot(), t.unstagedSnapshot())
	}
	t.pruneFilesChoice()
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
	if t.changesSel == nil || t.changesSel.PeekLen() == 0 {
		return
	}
	keep := make(map[string]struct{}, len(st)+len(un))
	for _, f := range st {
		keep[f.Path] = struct{}{}
	}
	for _, f := range un {
		keep[f.Path] = struct{}{}
	}
	for _, path := range t.changesSel.PeekKeys() {
		if _, ok := keep[path]; !ok {
			t.changesSel.Delete(path)
		}
	}
	if anchor := t.changesAnchor.Peek(); anchor != "" {
		if _, ok := keep[anchor]; !ok {
			t.changesAnchor.Set("")
		}
	}
}
