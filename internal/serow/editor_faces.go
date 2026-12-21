package serow

// editor_faces.go seats the code and markdown-preview tab bodies on the
// editor.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// codeTabBody is a code tab's content face with its own editor state.
func (a *App) codeTabBody(t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	if ft.simple {
		a.simpleTabBody(t, ft, tk, sz)
		return
	}
	if ft.external {
		a.externalTabBody(t, ft, tk, sz)
		return
	}
	path := ft.path
	// Aim the reader cache at the tab's path; a dirty reader buffer on a
	// different file flushes before it loses its aim.
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
	// A conflicted file opens the merge editor: incoming and current
	// sides over the editable result. Its view state has no pane
	// binding, so a doc landing still remakes the page for it.
	if t.conflictPath(path) && t.mergeSnapshot().Active() {
		seat := a.seatCodeDoc(t, ft, tk, sz)
		t.noteFileBase(ft, seat.doc)
		t.applyFileDraft(ft)
		a.mergePane(t, ft, seat.ed, tk, sz)
		return
	}
	// The code tab rides the same working pane card and follows a doc
	// landing through paneVer, repainting the face in place.
	a.workPane(tk, sz, "reader pane", func() {
		ui.DynamicOn(t.paneVer.Get, func(int) {
			seat := a.seatCodeDoc(t, ft, tk, sz)
			a.clearMergeDecorations(ft)
			views.DocView(seat.doc, views.Params{
				Path: path, Head: seat.header, Guard: seat.guard,
				Editor: seat.ed, Focus: ft.focusEd,
				Restore:       !a.overlayTakesKeyboard(),
				OnHover:       func(r editor.HoverRequest) { a.codeHover(t, path, r) },
				OnDefinition:  func(off int) { a.codeDefinition(t, path, off) },
				OnReferences:  func(off int) { a.codeReferences(t, path, off) },
				OnCompletion:  func(r editor.CompletionRequest) { a.codeCompletion(t, path, r) },
				OnInput:       func(ev ui.InputEvent) { a.codeEditorInput(t, path, ev) },
				OnEditorBox:   func(box ui.Rect) { t.editorBox = box },
				OnPointerMove: func(x, y float32) { t.noteEditorPointer(ft.ed, x, y) },
				OnEditorPaint: func(p *ui.Painter, box ui.Rect) { a.paintBlameColumn(t, ft.ed, tk, p, box) },
			}, a.filesChrome(t, tk, sz), tk, sz)
			if seat.ed != nil {
				ft.focusEd = false
			}
			// A Go to Symbol caret move waits for the editor the frame built.
			t.applyPendingGoto(ft)
			// The file's blame column rides the tab's own editor state.
			a.blameTick(t, path, seat.header, ft.ed, codeBlameCan(seat.doc, ft, seat.header, path))
			t.noteFileBase(ft, seat.doc)
			t.applyFileDraft(ft)
		})
	})
}

// codeDocSeat is the code face's doc, header, guard and editor seat.
type codeDocSeat struct {
	doc    *files.Doc
	header string
	guard  views.Guard
	ed     *editor.State
}

// seatCodeDoc aims the reader at the tab's path and builds its editor
// seat from the landed doc. It reruns on paneVer, so a doc landing picks
// up the fresh snapshot while an existing buffer keeps its caret.
func (a *App) seatCodeDoc(t *workspaceTab, ft *fileTab, tk theme, sz metrics) codeDocSeat {
	path := ft.path
	// A flush that rewrote this file asks the face to rebuild from the
	// re-read doc; the flag keeps every editor write on the UI thread.
	t.reloadFlushedTab(ft)
	header, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	a.wantReader(t, path)
	doc := t.readerSnapshot(header, path)
	busy := t.readerBusyNow()

	// A deleted file still has its recovered draft: build the editor from
	// the draft alone so the user can see it, and let the save recreate
	// the file instead of raising a stale-baseline conflict.
	if doc == nil && ft.ed == nil && ft.pendingDraft != nil && header != "" && !unborn && !busy &&
		t.readerFailedKey() == files.Key(header, path) {
		text := *ft.pendingDraft
		ft.pendingDraft, ft.pendingBase = nil, ""
		// Set on an empty buffer is the edit that makes the recovered
		// text dirty against the zero save baseline.
		buf := editor.NewBuffer("")
		buf.Set(text)
		buf.SetLanguage(editor.LanguageFor(path))
		ft.ed = &editor.State{Buffer: buf}
		ft.edKey = files.Key(header, path)
		ft.base = git.MissingStamp
		if ft.draftCaret != nil {
			ft.ed.GoTo(editor.Pos{Line: ft.draftCaret.line, Col: ft.draftCaret.col})
			ft.ed.SetScrollY(float64(ft.draftCaret.scrollY))
			ft.draftCaret = nil
		}
	}

	ch := a.filesChrome(t, tk, sz)
	guard := docGuard(doc, header, unborn, headBusy, t.treeHeadFailedNow())
	// A guard face paints instead of the editor, so the seat is not built
	// under it; building here would key the buffer to a still-unsettled
	// HEAD and rebuild (losing the caret) once the probe landed.
	var ed *editor.State
	if guard == views.GuardNone {
		ed = prepareDocEditor(editorSeat{&ft.ed, &ft.edKey, &ft.savedVer}, doc, header, path, ch.Restore)
	}
	return codeDocSeat{doc: doc, header: header, guard: guard, ed: ed}
}

// previewTabBody renders the markdown preview from the live source
// buffer, else the loaded doc.
func (a *App) previewTabBody(t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	path := ft.path
	if text, ok := t.sourceBufferText(path); ok {
		a.workPane(tk, sz, "reader pane", func() {
			a.readerMarkdownText(t, path, text, tk, sz)
		})
		return
	}
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
	a.workPane(tk, sz, "reader pane", func() {
		// The preview follows a doc landing through paneVer, re-reading the
		// snapshot in place instead of remaking the page.
		ch := a.filesChrome(t, tk, sz)
		ui.DynamicOn(t.paneVer.Get, func(int) {
			header, unborn, headBusy := t.treeHeadState()
			a.wantTreeHead(t)
			a.wantReader(t, path)
			doc := t.readerSnapshot(header, path)
			views.DocView(doc, views.Params{
				Path: path, Head: header,
				Guard:    docGuard(doc, header, unborn, headBusy, t.treeHeadFailedNow()),
				Preview:  true,
				ReadOnly: true,
			}, ch, tk, sz)
		})
	})
}

// sourceBufferText returns the open source tab's buffer for path.
func (t *workspaceTab) sourceBufferText(path string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind != fileCode || ft.path != path {
			continue
		}
		if ft.ed != nil {
			return ft.ed.Buffer.String(), true
		}
		// A restored draft whose source tab has not been built yet still
		// feeds the preview; the source applies it on activation.
		if ft.pendingDraft != nil {
			return *ft.pendingDraft, true
		}
	}
	return "", false
}
