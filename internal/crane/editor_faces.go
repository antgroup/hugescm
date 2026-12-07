package crane

// editor_faces.go seats the code and markdown-preview tab bodies on the
// editor.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// codeTabBody is a code tab's content face with its own editor state.
func (a *App) codeTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	if ft.simple {
		a.simpleTabBody(c, t, ft, tk, sz)
		return
	}
	if ft.external {
		a.externalTabBody(c, t, ft, tk, sz)
		return
	}
	path := ft.path
	// A flush that rewrote this file asks the face to rebuild from the
	// re-read doc; the flag keeps every editor write on the UI thread.
	t.reloadFlushedTab(ft)
	header, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	// Aim the reader cache at the tab's path; a dirty reader buffer on a
	// different file flushes before it loses its aim.
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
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

	// The code tab rides the same working pane card.
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, doc, views.Params{
			Path: path, Head: header, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
			HeadFailed: t.treeHeadFailedNow(),
			EdState:    &ft.ed, EdKey: &ft.edKey, Saved: &ft.savedVer, Focus: &ft.focusEd,
			OnHover:      func(r editor.HoverRequest) { a.codeHover(t, path, r) },
			OnDefinition: func(off int) { a.codeDefinition(t, path, off) },
			OnReferences: func(off int) { a.codeReferences(t, path, off) },
			OnCompletion: func(r editor.CompletionRequest) { a.codeCompletion(t, path, r) },
		}, a.filesChrome(c, t, tk, sz), tk, sz)
		// A Go to Symbol caret move waits for the editor the frame built.
		t.applyPendingGoto(ft)
		// The caret line's blame rides the tab's own editor state.
		a.blameTick(t, path, header, ft.ed, codeBlameCan(doc, ft, header, path))
		t.noteFileBase(ft, doc)
		t.applyFileDraft(ft)
	})
}

// previewTabBody renders the markdown preview from the live source
// buffer, else the loaded doc.
func (a *App) previewTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	path := ft.path
	if text, ok := t.sourceBufferText(path); ok {
		a.workPane(c, tk, sz, "reader pane", func() {
			a.readerMarkdownText(c, t, text, tk, sz)
		})
		return
	}
	header, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
	a.wantReader(t, path)
	doc := t.readerSnapshot(header, path)
	busy := t.readerBusyNow()
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, doc, views.Params{
			Path: path, Head: header, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
			HeadFailed: t.treeHeadFailedNow(), Preview: true,
		}, a.filesChrome(c, t, tk, sz), tk, sz)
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
