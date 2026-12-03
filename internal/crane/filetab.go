package crane

// filetab.go manages the open-file tabs.

import (
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// openCodeTab opens or activates a file's source tab.
// A markdown file opens both source and preview; the source is active.
func (a *App) openCodeTab(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	if readerMarkdownQualifier(path) {
		a.openMarkdownTabs(t, path)
		return
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
			// an explicit open re-claims the keyboard and pins a preview
			t.openFiles[i].focusEd = true
			t.openFiles[i].preview = false
			a.activateFileTab(t, i)
			return
		}
	}
	t.openFiles = append(t.openFiles, fileTab{kind: fileCode, path: path})
	a.activateFileTab(t, len(t.openFiles)-1)
}

// openMarkdownTabs ensures a markdown file's source and preview tabs.
func (a *App) openMarkdownTabs(t *workspaceTab, path string) {
	src, prev := -1, -1
	for i := range t.openFiles {
		if t.openFiles[i].path != path {
			continue
		}
		switch t.openFiles[i].kind {
		case fileCode:
			src = i
		case filePreview:
			prev = i
		}
	}
	if src < 0 {
		t.openFiles = append(t.openFiles, fileTab{kind: fileCode, path: path})
		src = len(t.openFiles) - 1
	}
	if prev < 0 {
		// insert the preview right after the source
		at := src + 1
		t.openFiles = append(t.openFiles, fileTab{})
		copy(t.openFiles[at+1:], t.openFiles[at:])
		t.openFiles[at] = fileTab{kind: filePreview, path: path}
		if t.activeFile >= at {
			t.activeFile++
		}
	}
	// the source seat takes the pen
	t.openFiles[src].focusEd = true
	a.activateFileTab(t, src)
}

// openCodePreview opens a file in the tree's single preview seat: a click
// browses, the next click replaces the seat's file, and a double click or
// the first edit pins it.
func (a *App) openCodePreview(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	// Markdown's source+preview pair stays the explicit, pinned pair.
	if readerMarkdownQualifier(path) {
		a.openCodeTab(t, path)
		return
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
			a.activateFileTab(t, i)
			return
		}
	}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind != fileCode || !ft.preview {
			continue
		}
		if ft.dirty() {
			ft.preview = false // an edit pins the seat; take another
			continue
		}
		a.retargetPreview(t, i, path)
		a.activateFileTab(t, i)
		return
	}
	t.openFiles = append(t.openFiles, fileTab{kind: fileCode, path: path, preview: true})
	a.activateFileTab(t, len(t.openFiles)-1)
}

// retargetPreview points a clean preview seat at another file, dropping
// the old file's editor and baselines.
func (a *App) retargetPreview(t *workspaceTab, i int, path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ft := &t.openFiles[i]
	ft.path = path
	ft.ed, ft.edKey = nil, ""
	ft.stampSaved(0)
	ft.base = ""
	ft.pendingDraft, ft.pendingBase, ft.draftCaret = nil, "", nil
	ft.pendingGoto = nil
}

// pinFileTab turns the preview seat on path into an ordinary tab.
func (a *App) pinFileTab(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind == fileCode && ft.path == path {
			ft.preview = false
			a.activateFileTab(t, i)
			return
		}
	}
	a.openCodeTab(t, path) // not open: open it pinned
}

// pinDirtyPreview pins a preview seat the user just edited.
func pinDirtyPreview(ft *fileTab) {
	if ft != nil && ft.preview && ft.dirty() {
		ft.preview = false
	}
}

// openDiffTab opens or activates a file's diff tab on one side.
func (a *App) openDiffTab(t *workspaceTab, path string, staged bool) {
	if t == nil || path == "" {
		return
	}
	key := diffKey(path, staged)
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileDiff && t.openFiles[i].path == key {
			a.activateFileTab(t, i)
			return
		}
	}
	t.openFiles = append(t.openFiles, fileTab{kind: fileDiff, path: key})
	a.activateFileTab(t, len(t.openFiles)-1)
}

// fileTabIdent returns a tab's identity string.
func fileTabIdent(ft *fileTab) string {
	if ft.kind == filePreview {
		return "preview:" + ft.path
	}
	return ft.path
}

// activateFileTab makes openFiles[i] the main area's tab.
func (a *App) activateFileTab(t *workspaceTab, i int) {
	if t == nil || i < 0 || i >= len(t.openFiles) {
		return
	}
	// A symbol picker belongs to the face it opened over; a switch retires it.
	if a.symbolOpen {
		a.symbolReset()
	}
	// recents follow use order, not strip order: a switch stamps the seat
	t.fileUse++
	t.openFiles[i].lastUse = t.fileUse
	if t.activeFile == i {
		return
	}
	t.activeFile = i
	if ft := &t.openFiles[i]; ft.kind == fileCode {
		// a switched-to code tab takes the keyboard; AutoFocus alone
		// only fires when the editor node is born
		ft.focusEd = true
		if !ft.external {
			a.parkReaderEdits(t, ft.path)
			a.flushReaderEdits(t, ft.path)
			t.mu.Lock()
			if moved := t.selPath != ft.path; moved {
				t.selPath = ft.path
				t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
			}
			t.mu.Unlock()
		}
	}
	a.invalidate()
}

// closeFileTab removes openFiles[i] and activates a neighbor.
func (a *App) closeFileTab(t *workspaceTab, i int) {
	if t == nil || i < 0 || i >= len(t.openFiles) {
		return
	}
	if a.symbolOpen {
		a.symbolReset()
	}
	closedCode, closedPath := t.openFiles[i].kind == fileCode, t.openFiles[i].path
	t.openFiles = append(t.openFiles[:i], t.openFiles[i+1:]...)
	switch {
	case i == t.activeFile:
		t.activeFile = -1 // the no-op activation guard stands down
		if i < len(t.openFiles) {
			a.activateFileTab(t, i) // the right neighbor slid into the slot
		} else if i > 0 {
			// at the strip's end, the left neighbor takes the face
			a.activateFileTab(t, i-1)
		}
	case i < t.activeFile:
		t.activeFile--
	}
	if len(t.openFiles) == 0 {
		// The last tab takes the Files pick with it: the face returns to
		// its empty state instead of the closed file's reader. Park the
		// reader's buffer first so a pending edit still lands.
		a.parkReaderEdits(t, "")
		t.mu.Lock()
		t.selPath = ""
		t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
		t.mu.Unlock()
	}
	if closedCode && closedPath != "" {
		t.mu.Lock()
		if t.fileHistPath == closedPath {
			t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen, t.fileHistFailed = "", "", false, false
		}
		t.mu.Unlock()
	}
	a.invalidate()
}

// fileTabLabel returns the strip label for one tab.
func (t *workspaceTab) fileTabLabel(ft *fileTab) string {
	switch ft.kind {
	case fileCode:
		return filepath.Base(ft.path)
	case filePreview:
		// the preview names its file and its mode
		return filepath.Base(ft.path) + " Preview"
	}
	path := diffPathOf(ft.path)
	staged := ft.diffMode == diffStaged ||
		(ft.diffMode == diffAuto && strings.HasPrefix(ft.path, "S:"))
	return fileTabDiffLetter(t, path, staged) + " " + filepath.Base(path)
}

// fileTabDiffLetter reads the side's porcelain letter from the status rows.
func fileTabDiffLetter(t *workspaceTab, path string, staged bool) string {
	rows := mergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
	for _, f := range rows {
		if f.Path != path {
			continue
		}
		at := 1
		if staged {
			at = 0
		}
		if letter := rawMark(f, at); letter != ' ' {
			return string(letter)
		}
		// the side's letter is blank; the other side tells the story
		if letter := rawMark(f, 1-at); letter != ' ' {
			return string(letter)
		}
	}
	return "M"
}

// textMeasurer is the width measurer both build and paint passes share.
type textMeasurer interface {
	MeasureText(width float32, spans ...ui.Span) (float32, float32)
}

// tabLabelFit clips a label to the room it is given.
func tabLabelFit(m textMeasurer, s string, size, maxW float32) string {
	if maxW <= 0 {
		return ""
	}
	// measure at a no-wrap width so a wrappable label cannot fake a fit
	if w, _ := m.MeasureText(1e5, ui.Span{Text: s, Size: size, Weight: 500}); w <= maxW {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + "…"
		if w, _ := m.MeasureText(1e5, ui.Span{Text: cand, Size: size, Weight: 500}); w <= maxW {
			return cand
		}
	}
	return ""
}

// fileTabChip measures one tab chip's shrink-to-fit geometry.
func fileTabChip(m textMeasurer, label string, sz metrics) (w float32, fitted string) {
	// measure at a no-wrap width; a hyphenated label would lie
	run, _ := m.MeasureText(1e5, ui.Span{Text: label, Size: sz.TabText, Weight: 500})
	if natural := sz.TabChipPad + run + sz.XS + sz.TabCloseHit + sz.XS; natural <= sz.TabMax {
		return max(natural, sz.TabMin), label
	}
	budget := sz.TabMax - sz.TabChipPad - sz.XS - sz.TabCloseHit - sz.XS
	return sz.TabMax, tabLabelFit(m, label, sz.TabText, budget)
}

// closeActiveFileTab closes the active file tab.
func (a *App) closeActiveFileTab() {
	t := a.tab()
	if t == nil || t.activeFile < 0 {
		return
	}
	a.requestCloseFileTab(t, t.activeFile)
}

// cycleFileTab walks the open set as a ring.
func (a *App) cycleFileTab(dir int) {
	t := a.tab()
	// nil must be checked first; len(t.openFiles) would dereference it
	if t == nil {
		return
	}
	n := len(t.openFiles)
	if n == 0 {
		return
	}
	a.activateFileTab(t, (t.activeFile+dir+n)%n)
}

// savedAt reports the buffer version last written to disk.
func (ft *fileTab) savedAt() uint64 { return atomic.LoadUint64(&ft.savedVer) }

// stampSaved records ver as the on-disk version.
func (ft *fileTab) stampSaved(ver uint64) { atomic.StoreUint64(&ft.savedVer, ver) }

// readerSavedAt reports the fallback face's save baseline.
// beginFileSave claims the tab's write slot and snapshots its buffer.
// The version and disk baseline ride the same snapshot as the text, so
// edits typed while the write is in flight stay dirty. ok=false means a
// write is already running (or the face has no editable editor).
func (t *workspaceTab) beginFileSave(ft *fileTab) (path string, content []byte, ver uint64, base string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ft.saving || ft.ed == nil || ft.ed.ReadOnly {
		return "", nil, 0, "", false
	}
	snap := ft.ed.Buffer.Snapshot()
	ft.saving = true
	return ft.path, bufferBytes(snap), snap.Version(), ft.base, true
}

// finishFileSave releases the slot and stamps the saved version on the
// tab that still holds ident: a close may have shifted the slice. On
// success the written bytes' stamp becomes the next baseline.
func (t *workspaceTab) finishFileSave(ident string, ver uint64, base string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if fileTabIdent(ft) != ident {
			continue
		}
		ft.saving = false
		if ok {
			ft.stampSaved(ver)
			ft.base = base
		}
		return
	}
}

// claimFileSave marks the tab ident as writing; false when a write is
// already in flight or the seat is gone.
func (t *workspaceTab) claimFileSave(ident string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		if fileTabIdent(&t.openFiles[i]) != ident {
			continue
		}
		if t.openFiles[i].saving {
			return false
		}
		t.openFiles[i].saving = true
		return true
	}
	return false
}

// dirty reports whether the tab has unsaved work. A pending crash draft is
// unsaved work too, even before its editor is built on activation.
func (ft *fileTab) dirty() bool {
	if ft.pendingDraft != nil {
		return true
	}
	return ft.ed != nil && !ft.ed.ReadOnly && ft.ed.Buffer.Version() != ft.savedAt()
}

// materializeDraft builds the editor a pending crash draft needs, so close
// and save-all paths can write it instead of treating the tab as clean.
func materializeDraft(ft *fileTab) {
	if ft == nil || ft.pendingDraft == nil {
		return
	}
	buf := editor.NewBuffer("")
	buf.Set(*ft.pendingDraft)
	st := &editor.State{Buffer: buf}
	if ft.draftCaret != nil {
		st.GoTo(editor.Pos{Line: ft.draftCaret.line, Col: ft.draftCaret.col})
		st.SetScrollY(float64(ft.draftCaret.scrollY))
	}
	if ft.pendingBase != "" {
		ft.base = ft.pendingBase
	}
	ft.ed = st
	ft.pendingDraft, ft.pendingBase, ft.draftCaret = nil, "", nil
}

// saveFace writes the visible editor's buffer back to the worktree.
func (a *App) saveFace() {
	t := a.tab()
	if t == nil || a.repoRoot() == "" {
		return
	}
	if a.saveConflictActive() {
		return // the conflict dialog owns the save chord until answered
	}
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode {
		if ft.ed == nil && ft.pendingDraft != nil {
			materializeDraft(ft)
		}
		if ft.ed == nil || ft.ed.ReadOnly {
			return
		}
		if !ft.dirty() {
			return // nothing to write — the chord is a no-op, not a scan
		}
		ident := fileTabIdent(ft)
		path, content, ver, base, ok := t.beginFileSave(ft)
		if !ok {
			return
		}
		go func() {
			ctx, cancel := t.writeCtx()
			err := t.backend.WriteFileChecked(ctx, path, content, base)
			cancel()
			if err != nil {
				t.finishFileSave(ident, ver, "", false)
				if a.raiseSaveConflict(t.backend, ident, false, "", path, content, ver, err) {
					return
				}
				t.repoErr("save", err)
			} else {
				t.finishFileSave(ident, ver, fileStamp(content), true)
				// A save moves the worktree, not HEAD: the status lanes
				// refresh, the Files caches stay (clearing them blanked
				// the open editor for a skeleton frame).
				t.loadStatus()
			}
			a.invalidate()
		}()
		return
	}
	// the fallback face edits only while its key still matches the doc
	if t.readerEditor != nil && !t.readerEditor.ReadOnly && t.readerListKey != "" {
		path := t.selPath
		if path == "" {
			return
		}
		snap := t.readerEditor.Buffer.Snapshot()
		st, key := t.readerEditor, t.readerListKey
		content, ver := bufferBytes(snap), snap.Version()
		t.mu.Lock()
		base := t.readerBase
		t.mu.Unlock()
		go func() {
			ctx, cancel := t.writeCtx()
			err := t.backend.WriteFileChecked(ctx, path, content, base)
			cancel()
			if err == nil {
				t.mu.Lock()
				if t.readerEditor == st && t.readerListKey == key {
					atomic.StoreUint64(&t.readerSavedVer, ver)
					t.readerBase = fileStamp(content)
				}
				t.mu.Unlock()
				t.loadStatus()
			} else if a.raiseSaveConflict(t.backend, "", true, key, path, content, ver, err) {
				return
			} else {
				t.repoErr("save", err)
			}
			a.invalidate()
		}()
	}
}

// requestCloseFileTab is every close entrance's gate.
func (a *App) requestCloseFileTab(t *workspaceTab, i int) {
	if t == nil || i < 0 || i >= len(t.openFiles) {
		return
	}
	a.mu.Lock()
	gated := a.unsavedConfirm || a.unsavedBusy || a.saveConflictActiveLocked()
	a.mu.Unlock()
	if gated {
		return // one unsaved dialog at a time
	}
	ft := &t.openFiles[i]
	if !ft.dirty() {
		a.closeFileTab(t, i)
		return
	}
	a.mu.Lock()
	if a.confirmDirty {
		a.mu.Unlock()
		return // one confirm at a time, wherever the click came from
	}
	a.confirmDirty = true
	a.confirmDirtyIdx = i
	a.confirmDirtyKey = fileTabIdent(ft)
	a.mu.Unlock()
	a.invalidate()
}

// dirtyCloseConfirmed answers the close dialog's choice.
func (a *App) dirtyCloseConfirmed(answer int) {
	// tab() takes a.mu itself: resolve the tab before claiming the lock,
	// or the dialog's every button deadlocks the frame.
	t := a.tab()
	a.mu.Lock()
	idx, key := a.confirmDirtyIdx, a.confirmDirtyKey
	a.confirmDirty = false
	a.mu.Unlock()
	if t == nil || idx < 0 || idx >= len(t.openFiles) || fileTabIdent(&t.openFiles[idx]) != key {
		return
	}
	ft := &t.openFiles[idx]
	switch answer {
	case 2: // Save & close
		if ft.ed == nil && ft.pendingDraft != nil {
			materializeDraft(ft)
		}
		if ft.ed == nil || ft.ed.ReadOnly {
			a.closeFileTab(t, idx) // nothing editable survived the dialog
			return
		}
		snap := ft.ed.Buffer.Snapshot()
		content := bufferBytes(snap)
		ver, ident := snap.Version(), key
		t.mu.Lock()
		ft.saving = true
		base := ft.base
		t.mu.Unlock()
		idxI, b, path := idx, t.backend, ft.path
		go func() {
			ctx, cancel := t.writeCtx()
			err := b.WriteFileChecked(ctx, path, content, base)
			cancel()
			if err != nil {
				t.finishFileSave(ident, ver, "", false)
				if a.raiseSaveConflict(t.backend, ident, false, "", path, content, ver, err) {
					return
				}
				t.repoErr("save", err)
			} else {
				t.finishFileSave(ident, ver, fileStamp(content), true)
				a.mu.Lock()
				a.pendingCloseIdx = idxI
				a.pendingCloseKey = key
				a.mu.Unlock()
				t.loadStatus()
			}
			a.invalidate()
		}()
	case 1: // Discard
		a.closeFileTab(t, idx)
	}
}

// pendingCloseRun lands a close that waited for a save.
func (a *App) pendingCloseRun() {
	a.mu.Lock()
	idx, key := a.pendingCloseIdx, a.pendingCloseKey
	a.pendingCloseIdx = -1
	a.mu.Unlock()
	t := a.tab()
	if idx < 0 || key == "" || t == nil || idx >= len(t.openFiles) || fileTabIdent(&t.openFiles[idx]) != key {
		return
	}
	if ft := &t.openFiles[idx]; ft.dirty() && ft.ed != nil && !ft.ed.ReadOnly {
		return // the save's own race: never close over unsaved text
	}
	a.closeFileTab(t, idx)
}
