package serow

// comparestate.go carries the reference comparison's state, loaders and
// verbs: "Compare with…" entry points, the changed-file walk and the
// picked file's two-sided patch.

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// compareState is the comparison tab's state. One compare tab per
// workspace tab; a new comparison re-aims it. Guarded by workspaceTab.mu.
type compareState struct {
	cmpBase, cmpHead           string // revisions; cmpHead "" = working tree
	cmpBaseLabel, cmpHeadLabel string
	cmpFiles                   []git.CompareFile
	cmpFilesKey                string // base\x00head the landed rows answer
	cmpFilesBusy               string // key the walk loader is running for
	cmpFilesFailed             bool
	cmpSel                     string // picked file path; "" = list face
	cmpPatch                   *diff.Pair
	cmpPatchKey                string // base\x00head\x00path the patch answers
	cmpPatchBusy               string
	cmpPatchFailed             string // the key whose patch read failed
}

// compareTabPath is the compare tab's identity and session path; ".."
// cannot appear in a git ref name, so the split stays unambiguous.
func compareTabPath(base, head string) string { return base + ".." + head }

// compareCacheKey names one comparison's landed rows.
func compareCacheKey(base, head string) string { return base + "\x00" + head }

// comparePatchCacheKey names one comparison file's landed patch.
func comparePatchCacheKey(base, head, path string) string {
	return base + "\x00" + head + "\x00" + path
}

// shortRev trims a revision to the seven-character label the UI shows.
func shortRev(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}

// compareLabels reads the active comparison's side labels.
func (t *workspaceTab) compareLabels() (base, head string) {
	if t == nil {
		return "", ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cmpBaseLabel, t.cmpHeadLabel
}

// openCompare opens or re-aims the comparison tab for base ← head.
// head == "" compares the base revision against the working tree.
func (a *App) openCompare(t *workspaceTab, base, head, baseLabel, headLabel string) {
	if t == nil || base == "" {
		return
	}
	if baseLabel == "" {
		baseLabel = base
	}
	if head == "" {
		if headLabel == "" {
			headLabel = i18n.T("Working Tree")
		}
	} else if headLabel == "" {
		headLabel = head
	}
	key := compareCacheKey(base, head)
	t.mu.Lock()
	if compareCacheKey(t.cmpBase, t.cmpHead) != key {
		t.cmpFiles, t.cmpFilesKey, t.cmpFilesBusy, t.cmpFilesFailed = nil, "", "", false
		t.cmpPatch, t.cmpPatchKey, t.cmpPatchBusy, t.cmpPatchFailed = nil, "", "", ""
	}
	t.cmpBase, t.cmpHead = base, head
	t.cmpBaseLabel, t.cmpHeadLabel = baseLabel, headLabel
	t.cmpSel = ""
	t.mu.Unlock()

	tabPath := compareTabPath(base, head)
	idx := -1
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCompare {
			idx = i
			t.openFiles[i].path = tabPath
			break
		}
	}
	if idx < 0 {
		t.openFiles = append(t.openFiles, fileTab{kind: fileCompare, path: tabPath})
		idx = len(t.openFiles) - 1
	}
	// History/Graph/Stashes and Diagnostics own the main area; the
	// comparison is a file tab, so land on Changes to show the strip.
	if vcsFaceView(t.viewSel) || t.viewSel == viewDiagnostics {
		t.viewSel = viewChanges
	}
	a.activateFileTab(t, idx)
	a.invalidate()
}

// selectCompareFile picks one comparison row for the diff face.
func (t *workspaceTab) selectCompareFile(path string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.cmpSel = path
	t.cmpPatchFailed = ""
	t.mu.Unlock()
}

// compareMenuItems appends the commit-row compare verbs to a History /
// Graph row's context menu. rev names the row's side (the comparison's
// head for "Compare with…", its base for the working-tree form). The
// merge-base verb lives on ref rows: every History row is an ancestor of
// HEAD, so its merge base with HEAD is the row itself.
func (a *App) compareMenuItems(m *ui.Menu, t *workspaceTab, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	if label == "" {
		label = rev
	}
	m.Item(i18n.T("Compare with…")).OnClick(func() {
		a.promptComparePicker(t, rev, label)
	})
	m.Item(i18n.T("Compare with Working Tree")).OnClick(func() {
		a.openCompare(t, rev, "", label, i18n.T("Working Tree"))
	})
}

// promptComparePicker opens the branch picker in compare mode: choosing
// a ref, remote branch, tag or recent commit picks it as the base.
func (a *App) promptComparePicker(t *workspaceTab, headRev, headLabel string) {
	if t == nil || headRev == "" {
		return
	}
	if headLabel == "" {
		headLabel = headRev
	}
	a.ensurePickerSignals()
	a.branchPicker.mode = ""
	a.branchPicker.renameFrom = ""
	a.branchPicker.compareFor = headRev
	a.branchPicker.compareLabel = headLabel
	a.branchPicker.placeholder.Set(i18n.Sprintf("Select a reference to compare with %s", headLabel))
	a.branchPicker.query.Set("")
	a.branchPicker.sel.Set(0)
	a.branchPicker.revealed.Set(-1)
	a.branchPicker.listScroll = *ui.NewScrollState()
	a.branchPicker.open.Set(true)
	go t.loadBranches()
	go t.loadRefs()
	a.invalidate()
}

// comparePick consumes the compare picker's pick as the base side.
func (a *App) comparePick(t *workspaceTab, baseRev, baseLabel string) {
	headRev, headLabel := a.branchPicker.compareFor, a.branchPicker.compareLabel
	a.branchPicker.compareFor, a.branchPicker.compareLabel = "", ""
	if baseLabel == "" {
		baseLabel = baseRev
	}
	a.openCompare(t, baseRev, headRev, baseLabel, headLabel)
}

// compareWithMergeBase resolves merge-base(HEAD, rev) off the frame and
// opens the comparison from that ancestor to the picked revision.
func (a *App) compareWithMergeBase(t *workspaceTab, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	if label == "" {
		label = rev
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	go func() {
		ctx, cancel := t.readCtx()
		mb, err := b.MergeBase(ctx, "HEAD", rev)
		cancel()
		if t.closed.Load() {
			return
		}
		if err != nil {
			t.repoErr("merge base", err)
			return
		}
		if mb == "" {
			a.postUI(func() { a.toast("error", "No common ancestor") })
			return
		}
		baseLabel := i18n.T("Merge base") + " " + shortRev(mb)
		a.postUI(func() {
			if !t.closed.Load() {
				a.openCompare(t, mb, rev, baseLabel, label)
			}
		})
	}()
}

// loadCompareFiles runs one CompareFiles walk and lands the rows.
func (t *workspaceTab) loadCompareFiles() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	base, head := t.cmpBase, t.cmpHead
	key := compareCacheKey(base, head)
	if b == nil || base == "" || t.cmpFilesKey == key || t.cmpFilesBusy != "" || t.cmpFilesFailed {
		t.mu.Unlock()
		return
	}
	t.cmpFilesBusy = key
	t.mu.Unlock()

	ctx, cancel := t.readCtx()
	rows, err := b.CompareFiles(ctx, base, head)
	cancel()
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.cmpFilesBusy = ""
	still := compareCacheKey(t.cmpBase, t.cmpHead) == key
	if err != nil {
		if still {
			t.cmpFilesFailed = true
		}
		t.mu.Unlock()
		if still {
			t.repoErr("compare", err)
		}
		t.invalidate()
		return
	}
	if still {
		t.cmpFiles = rows
		t.cmpFilesKey = key
	}
	t.mu.Unlock()
	t.invalidate()
}

// retryCompare clears the failed walk so the next frame reads again.
func (t *workspaceTab) retryCompare() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.cmpFilesFailed = false
	t.cmpFilesBusy = ""
	t.cmpFilesKey = ""
	t.mu.Unlock()
	go t.loadCompareFiles()
}

// loadComparePatch reads the picked row's two sides and lands the pair.
func (t *workspaceTab) loadComparePatch() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	base, head, sel := t.cmpBase, t.cmpHead, t.cmpSel
	key := comparePatchCacheKey(base, head, sel)
	oldPath := sel
	filesReady := t.cmpFilesKey == compareCacheKey(base, head)
	for _, f := range t.cmpFiles {
		if f.Path == sel && f.Old != "" {
			oldPath = f.Old
			break
		}
	}
	if b == nil || base == "" || sel == "" || !filesReady || t.cmpPatchKey == key ||
		t.cmpPatchBusy != "" || t.cmpPatchFailed == key {
		t.mu.Unlock()
		return
	}
	t.cmpPatchBusy = key
	t.mu.Unlock()

	ctx, cancel := t.readCtx()
	defer cancel()
	read := func(rev, path string) blobSide {
		blob, err := b.ReadBlobAt(ctx, rev, path, git.MaxReaderBytes)
		return blobSide{Blob: blob, err: err}
	}
	var oldS, newS blobSide
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); oldS = read(base, oldPath) }()
	go func() { defer wg.Done(); newS = read(head, sel) }()
	wg.Wait()
	err := oldS.err
	if err == nil {
		err = newS.err
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.cmpPatchBusy = ""
	still := compareCacheKey(t.cmpBase, t.cmpHead) == compareCacheKey(base, head) && t.cmpSel == sel
	if err != nil {
		if still {
			t.cmpPatchFailed = key
		}
		t.mu.Unlock()
		if still {
			t.repoErr("compare diff "+sel, err)
		}
		t.invalidate()
		return
	}
	if still {
		t.cmpPatch = diff.NewPair(diffSide(oldS.Blob), diffSide(newS.Blob))
		t.cmpPatchKey = key
	}
	t.mu.Unlock()
	t.invalidate()
}
