package serow

// filetab.go manages the open-file tabs.

import (
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// openCodeTab opens or activates a file's source tab and records the
// stop on the visit stack. A markdown file opens its source alone; the
// rendered preview is the user's choice (the tab row's Preview toggle).
func (a *App) openCodeTab(t *workspaceTab, path string) {
	a.openCodeTabAt(t, path, true)
}

// openCodeTabAt is openCodeTab with the record gate: a back/forward move
// reopens a stop without pushing it again.
func (a *App) openCodeTabAt(t *workspaceTab, path string, record bool) {
	if t == nil || path == "" {
		return
	}
	if record {
		a.rememberNavCursor(t)
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
			// an explicit open re-claims the keyboard
			t.openFiles[i].focusEd = true
			a.activateFileTab(t, i)
			if record {
				a.recordNavOpen(t)
			}
			return
		}
	}
	t.openFiles = append(t.openFiles, fileTab{kind: fileCode, path: path, focusEd: true})
	a.activateFileTab(t, len(t.openFiles)-1)
	if record {
		a.recordNavOpen(t)
	}
}

// pinFileTab activates path's code tab (the double click's explicit
// open); a path that is not open yet opens as a normal tab.
func (a *App) pinFileTab(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind == fileCode && ft.path == path {
			a.activateFileTab(t, i)
			return
		}
	}
	a.openCodeTab(t, path) // not open: open it
}

// markdownPreviewVerb names the rendered-preview toggle in menus and
// tooltips: one string for the workbench's shelf verb and the editor
// form's tab menu.
func markdownPreviewVerb(open bool) string {
	if open {
		return i18n.T("Hide the rendered preview")
	}
	return i18n.T("Show the rendered preview")
}

// togglePreviewFace toggles the rendered preview of the active markdown
// face; any other file has nothing to toggle.
func (a *App) togglePreviewFace() {
	t := a.tab()
	if t == nil {
		return
	}
	ft := t.activeFileTab()
	if ft == nil || !files.MarkdownQualifier(ft.path) {
		return
	}
	a.toggleMarkdownPreview(t, ft.path)
}

// toggleMarkdownPreview shows or hides a markdown file's rendered
// sibling tab. Opening the source never creates the preview; this is the
// user's verb (the tab row's Preview toggle).
func (a *App) toggleMarkdownPreview(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == filePreview && t.openFiles[i].path == path {
			a.closeFileTab(t, i) // the neighbor (the source) takes the face
			return
		}
	}
	src := -1
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
			src = i
			break
		}
	}
	if src < 0 {
		a.openCodeTabAt(t, path, false)
		for i := range t.openFiles {
			if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
				src = i
				break
			}
		}
		if src < 0 {
			return
		}
	}
	// The rendered face sits right beside its source.
	at := src + 1
	t.openFiles = append(t.openFiles, fileTab{})
	copy(t.openFiles[at+1:], t.openFiles[at:])
	t.openFiles[at] = fileTab{kind: filePreview, path: path, previewSc: ui.NewScrollState()}
	if t.activeFile >= at {
		t.activeFile++
	}
	a.activateFileTab(t, at)
}

// markdownPreviewOpen reports a markdown file's rendered sibling tab.
func (t *workspaceTab) markdownPreviewOpen(path string) bool {
	if t == nil {
		return false
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == filePreview && t.openFiles[i].path == path {
			return true
		}
	}
	return false
}

// openDiffTab opens or activates a file's diff tab on one side.
func (a *App) openDiffTab(t *workspaceTab, path string, staged bool) {
	if t == nil || path == "" {
		return
	}
	key := diffKey(path, staged)
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileDiff && !t.openFiles[i].group && t.openFiles[i].path == key {
			a.activateFileTab(t, i)
			return
		}
	}
	t.openFiles = append(t.openFiles, fileTab{kind: fileDiff, path: key})
	a.activateFileTab(t, len(t.openFiles)-1)
}

// openGroupDiffTab opens the one group review tab for a comparison side,
// or re-aims an existing one at path. One tab per side (and folder
// scope): a second group tab would review the same set twice.
func (a *App) openGroupDiffTab(t *workspaceTab, mode diffMode, path, prefix string) {
	if t == nil {
		return
	}
	if mode == diffAuto {
		mode = diffWorktree
	}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind != fileDiff || !ft.group || ft.diffMode != mode || ft.groupPrefix != prefix {
			continue
		}
		if path != "" {
			ft.path = mode.key(path)
			ft.groupIndex = 0
		}
		a.activateFileTab(t, i)
		return
	}
	key := ""
	if path != "" {
		key = mode.key(path)
	}
	t.openFiles = append(t.openFiles, fileTab{
		kind: fileDiff, path: key, group: true, diffMode: mode, groupPrefix: prefix,
	})
	a.activateFileTab(t, len(t.openFiles)-1)
}

// fileTabAbsPath answers a code/preview tab's absolute file path for a
// standalone editor window; untitled and diff tabs have none.
func (a *App) fileTabAbsPath(t *workspaceTab, ft *fileTab) string {
	if ft == nil || ft.path == "" || ft.untitled != "" {
		return ""
	}
	if ft.kind != fileCode && ft.kind != filePreview {
		return ""
	}
	if filepath.IsAbs(ft.path) {
		return ft.path
	}
	root := a.repoRoot()
	if root == "" && t != nil {
		root = t.root
	}
	if root == "" {
		return ft.path
	}
	return filepath.Join(root, ft.path)
}

// fileTabIdent returns a tab's identity string.
func fileTabIdent(ft *fileTab) string {
	if ft.untitled != "" {
		// An unsaved buffer keeps its synthetic ident until Save As adopts
		// a path; every save slot and dialog keys on this string.
		return ft.untitled
	}
	if ft.kind == filePreview {
		return "preview:" + ft.path
	}
	if ft.group {
		// The group's identity is its side and scope, not the file it
		// happens to show.
		return "group:" + ft.diffMode.label() + ":" + ft.groupPrefix
	}
	return ft.path
}

// activateFileTab makes openFiles[i] the main area's tab.
func (a *App) activateFileTab(t *workspaceTab, i int) {
	if t == nil || i < 0 || i >= len(t.openFiles) {
		return
	}
	// The outgoing document's caret belongs to its visit before the
	// face changes.
	if t.activeFile != i {
		a.rememberNavCursor(t)
	}
	// A symbol picker belongs to the face it opened over; a switch retires it.
	if a.symbol.open.Peek() {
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
	if a.symbol.open.Peek() {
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
		// The editor form's only tab is its document: closing it closes
		// the window, as the workbench's last tab returns to welcome.
		if a.surface == surfaceEditor {
			a.invalidate()
			if a.mainWin != nil {
				a.mainWin.Close()
			}
			return
		}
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
		if ft.untitled != "" {
			return i18n.T("Untitled")
		}
		return filepath.Base(ft.path)
	case filePreview:
		// the preview names its file and its mode
		return filepath.Base(ft.path) + " Preview"
	case fileCompare:
		base, head := t.compareLabels()
		if base == "" && head == "" {
			return i18n.T("Compare")
		}
		return base + " ← " + head
	}
	if ft.group {
		word := "Changes"
		switch ft.diffMode {
		case diffStaged:
			word = "Staged"
		case diffAll:
			word = "All changes"
		}
		if ft.groupPrefix != "" {
			return filepath.Base(ft.groupPrefix) + " · " + word
		}
		return word
	}
	path := diffPathOf(ft.path)
	staged := ft.diffMode == diffStaged ||
		(ft.diffMode == diffAuto && strings.HasPrefix(ft.path, "S:"))
	return fileTabDiffLetter(t, path, staged) + " " + filepath.Base(path)
}

// fileTabDiffLetter reads the side's porcelain letter from the status rows.
func fileTabDiffLetter(t *workspaceTab, path string, staged bool) string {
	rows := files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
	for _, f := range rows {
		if f.Path != path {
			continue
		}
		at := 1
		if staged {
			at = 0
		}
		if letter := files.RawMark(f, at); letter != ' ' {
			return string(letter)
		}
		// the side's letter is blank; the other side tells the story
		if letter := files.RawMark(f, 1-at); letter != ' ' {
			return string(letter)
		}
	}
	return "M"
}

// textMeasurer is the width measurer both build and paint passes share.
type textMeasurer = chrome.Measurer

// tabLabelFit clips a label to the room it is given.
func tabLabelFit(m textMeasurer, s string, size, maxW float32) string {
	return chrome.FitLabel(m, s, size, maxW)
}

// fileTabChip measures one tab chip's shrink-to-fit geometry.
func fileTabChip(m textMeasurer, label string, sz metrics) (w float32, fitted string) {
	// measure at a no-wrap width; a hyphenated label would lie
	run, _ := m.MeasureText(1e5, ui.Span{Text: label, Style: style.Of(style.FontSize(sz.TabText), style.FontWeight(500))})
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
	if t == nil {
		return
	}
	if a.saveConflictActive() {
		return // the conflict dialog owns the save chord until answered
	}
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode {
		a.saveCodeFace(t, ft)
		return
	}
	a.saveReaderFace(t)
}

// saveCodeFace writes one code tab. An untitled or simple face goes to
// its own writer; a worktree face runs the checked write off the frame.
func (a *App) saveCodeFace(t *workspaceTab, ft *fileTab) {
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode {
		if ft.untitled != "" {
			a.saveUntitledTab(t, ft, nil)
			return
		}
		if ft.simple {
			a.saveSimpleTab(t, ft, nil)
			return
		}
		if a.repoRoot() == "" {
			return
		}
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
				t.finishFileSave(ident, ver, git.Stamp(content), true)
				// A save moves the worktree, not HEAD: the status lanes
				// refresh, the Files caches stay (clearing them blanked
				// the open editor for a skeleton frame).
				t.loadStatus()
			}
			a.invalidate()
		}()
		return
	}
}

// saveReaderFace writes the fallback reader's dirty buffer, which edits
// only while its key still matches the doc's.
func (a *App) saveReaderFace(t *workspaceTab) {
	// the fallback face edits only while its key still matches the doc
	if t.backend != nil && t.readerEditor != nil && !t.readerEditor.ReadOnly && t.readerListKey != "" {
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
					t.readerBase = git.Stamp(content)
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
	gated := a.unsavedConfirm.Peek() || a.unsavedBusy || a.saveConflictActiveLocked()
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
	if a.confirm.dirty.Peek() {
		a.mu.Unlock()
		return // one confirm at a time, wherever the click came from
	}
	a.confirm.dirty.Set(true)
	a.confirm.dirtyIdx = i
	a.confirm.dirtyKey = fileTabIdent(ft)
	a.mu.Unlock()
	a.invalidate()
}

// dirtyCloseConfirmed answers the close dialog's choice.
func (a *App) dirtyCloseConfirmed(answer int) {
	// tab() takes a.mu itself: resolve the tab before claiming the lock,
	// or the dialog's every button deadlocks the frame.
	t := a.tab()
	a.mu.Lock()
	idx, key := a.confirm.dirtyIdx, a.confirm.dirtyKey
	a.confirm.dirty.Set(false)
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
		if ft.untitled != "" {
			// Save & close on an unsaved buffer asks for its path first;
			// a canceled chooser leaves the tab open and dirty.
			if !a.prepareUntitledSave(t, ft) {
				return
			}
			idxI, keyI := idx, fileTabIdent(ft)
			a.saveSimpleTabForced(t, ft, func() {
				a.mu.Lock()
				a.confirm.closeIdx, a.confirm.closeKey = idxI, keyI
				a.mu.Unlock()
			}, true)
			return
		}
		if ft.simple {
			idxI, keyI := idx, key
			a.saveSimpleTab(t, ft, func() {
				a.mu.Lock()
				a.confirm.closeIdx, a.confirm.closeKey = idxI, keyI
				a.mu.Unlock()
			})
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
				t.finishFileSave(ident, ver, git.Stamp(content), true)
				a.mu.Lock()
				a.confirm.closeIdx = idxI
				a.confirm.closeKey = key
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
	idx, key := a.confirm.closeIdx, a.confirm.closeKey
	a.confirm.closeIdx = -1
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
