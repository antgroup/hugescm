package serow

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// docSkeletonDelay is how long a doc-less reader face keeps the bare
// paper before it paints the skeleton. The quality gate shows a loading
// face only past 300ms, and a worktree read lands well inside the window:
// opening a file paints its text on the frame after the click instead of
// flashing gray bars for one frame.
const docSkeletonDelay = 300 * time.Millisecond

// docSkeletonDue reports whether key's wait has run past the skeleton
// window. It starts the clock on a key's first miss and arms one timer
// that repaints the frame opening the skeleton, so a slow read still
// tells its story. The timer is per key: a new aim starts a new window.
func (a *App) docSkeletonDue(t *workspaceTab, key string) bool {
	if t == nil || t.closed.Load() {
		return true
	}
	now := time.Now()
	t.mu.Lock()
	if t.docWaitKey != key {
		t.clearDocWait()
		t.docWaitKey, t.docWaitSince = key, now
	}
	wait := now.Sub(t.docWaitSince)
	due := wait >= docSkeletonDelay
	if !due && t.docWaitTimer == nil {
		t.docWaitTimer = time.AfterFunc(docSkeletonDelay-wait, func() {
			t.mu.Lock()
			t.docWaitTimer = nil
			t.mu.Unlock()
			t.invalidate()
		})
	}
	t.mu.Unlock()
	return due
}

// endDocWait retires the skeleton clock once key's doc lands, so a later
// re-read of the same key gets its own window instead of a stale one.
// The caller holds tab.mu.
func (t *workspaceTab) endDocWait(key string) {
	if t.docWaitKey == key {
		t.clearDocWait()
	}
}

// ---- Files view: the reader ----
// parkReaderEdits flushes the fallback reader's dirty buffer before
// selPath moves away from it: navigating to another file must not drop
// text typed into the reader face.
func (a *App) parkReaderEdits(t *workspaceTab, next string) {
	a.writeReaderBuffer(t, next, true)
}

// flushReaderEdits writes the reader's own buffer (same path) before a
// code tab supersedes the face, so opening the tab never abandons the
// typed text.
func (a *App) flushReaderEdits(t *workspaceTab, path string) {
	a.writeReaderBuffer(t, path, false)
}

// writeReaderBuffer writes the reader's dirty buffer for one path. A
// moving flush requires the buffer's path to differ from next (the aim
// is leaving it); a same-path flush requires it to match. The write runs
// off the frame; a failure lands on the error banner like every backend
// error, and the cached doc plus any clean code tab on that path re-read
// so the saved text is what the window shows.
func (a *App) writeReaderBuffer(t *workspaceTab, next string, moving bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	key := t.readerListKey
	if !t.readerFlushable(key, next, moving) {
		t.mu.Unlock()
		return
	}
	st, old := t.readerEditor, files.KeyPath(key)
	snap := st.Buffer.Snapshot()
	b := t.backend
	base := t.readerBase
	t.readerFlushKey = key // one write per buffer at a time
	t.mu.Unlock()
	if b == nil {
		t.releaseReaderFlush(key)
		return
	}
	content, ver := bufferBytes(snap), snap.Version()
	go a.flushReaderWrite(t, b, st, key, old, content, ver, base)
}

// readerFlushable reports whether the reader buffer needs a flush; the
// caller holds tab.mu.
func (t *workspaceTab) readerFlushable(key, next string, moving bool) bool {
	st := t.readerEditor
	old := files.KeyPath(key)
	return !(key == "" || old == "" || st == nil || st.ReadOnly ||
		st.Buffer.Version() == t.readerSavedAt() || key == t.readerFlushKey ||
		(moving && old == next) || (!moving && old != next))
}

// releaseReaderFlush clears the write slot when it still belongs to key.
func (t *workspaceTab) releaseReaderFlush(key string) {
	t.mu.Lock()
	if t.readerFlushKey == key {
		t.readerFlushKey = ""
	}
	t.mu.Unlock()
}

// flushReaderWrite runs one reader buffer write off the frame.
func (a *App) flushReaderWrite(t *workspaceTab, b git.RepoBackend, st *editor.State, key, old string, content []byte, ver uint64, base string) {
	ctx, cancel := t.writeCtx()
	err := b.WriteFileChecked(ctx, old, content, base)
	cancel()
	if err != nil {
		t.releaseReaderFlush(key)
		if !t.closed.Load() {
			if a.raiseSaveConflict(b, "", true, key, old, content, ver, err) {
				return
			}
			t.repoErr("save "+old, err)
		}
		return
	}
	t.mu.Lock()
	if t.readerFlushKey == key {
		t.readerFlushKey = ""
	}
	if t.readerEditor == st && t.readerListKey == key {
		atomic.StoreUint64(&t.readerSavedVer, ver)
		t.readerBase = git.Stamp(content)
		// The cached doc still holds the pre-save text; drop it and
		// let the frame rebuild a clean code tab on the same path (the
		// face mutates its editor on the UI thread, so only a path
		// marker moves here).
		t.forgetDoc(key)
		t.readerFlushedPath = old
	}
	t.mu.Unlock()
	t.loadStatus()
	a.invalidate()
}

// reloadFlushedTab rebuilds a clean code tab whose file the reader's
// flush rewrote, so the face re-reads the saved text instead of keeping
// the pre-save buffer. Runs on the frame; the flush only moves a marker.
func (t *workspaceTab) reloadFlushedTab(ft *fileTab) {
	if t == nil || ft == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readerFlushedPath == "" || t.readerFlushedPath != ft.path {
		return
	}
	t.readerFlushedPath = ""
	// A tab with edits of its own keeps them: the flushed text is already
	// on disk beside them.
	if ft.ed != nil && !ft.dirty() {
		ft.ed, ft.edKey = nil, ""
	}
}

// wantReader keeps the landed doc aimed at the picked file. The read
// itself is worktree-first, so an unborn HEAD (or a probe still in
// flight) does not hold it back: the HEAD text only feeds the change
// bar, and wantTreeHead keeps asking for it separately.
func (a *App) wantReader(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	// The aim-and-occupy read is one locked look.
	t.mu.Lock()
	head := t.treeHead
	key := files.Key(head, path)
	stale := t.readerStale
	occupied := (t.readerKey == key && !stale) || t.readerBusy != ""
	failed := t.readerFailed == key
	t.mu.Unlock()
	if head == "" {
		a.wantTreeHead(t)
	}
	if occupied || (failed && a.errMsg() != "") {
		return
	}
	go t.loadReaderDoc(head)
}

// readerFailedKey names the key whose load last errored.
func (t *workspaceTab) readerFailedKey() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failedReaderKey()
}

// readerSnapshot hands the pane the landed doc for the current pick.
func (t *workspaceTab) readerSnapshot(head, path string) *files.Doc {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.docFor(head, path)
}

// readerBusyNow is the pane's busy read.
func (t *workspaceTab) readerBusyNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.busyReading()
}

// readerStaleNow reports whether a status landing marked the worktree doc
// for a reload.
func (t *workspaceTab) readerStaleNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.readerStale
}

// readerFaceShown reports whether the surface on screen reads the reader
// doc: the Files fallback reader, a code tab (its change bar) or a
// markdown preview. A diff tab or another view does not.
func (t *workspaceTab) readerFaceShown() bool {
	if t == nil {
		return false
	}
	if ft := t.activeFileTab(); ft != nil {
		return ft.kind == fileCode || ft.kind == filePreview
	}
	return t.viewSel == viewFiles && t.selPath != ""
}

// publishPane repaints the shown preview/diff/code/reader face on the
// frame: those faces key a DynamicOn on paneVer, so a landing repaints
// them in place. A conflict merge editor reads its doc at build time, so
// that one face keeps the full rebuild.
func (t *workspaceTab) publishPane() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		// A shown merge editor reads the doc at build time: its full
		// rebuild always lands at once.
		if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode &&
			!ft.simple && !ft.external && t.conflictPath(ft.path) && t.mergeSnapshot().Active() {
			t.paneVer.Update(func(v int) int { return v + 1 })
			t.app.invalidate()
			return
		}
		// A background tab's face is not mounted; bump at once. A shown
		// face's Dynamic remount must not take the element hearing a
		// release: it parks for a frame, so the frame drew any press that
		// arrived with it.
		if t != t.app.tab() {
			t.paneVer.Update(func(v int) int { return v + 1 })
			return
		}
		t.paneHeld, t.paneWait = true, false
	})
}

// publishPaneNow repaints the shown preview/diff face on this frame.
func (t *workspaceTab) publishPaneNow() {
	t.paneVer.Update(func(v int) int { return v + 1 })
}

// flushHeldRepaints lands the in-place repaints parked while a press may
// have been in flight. A hold waits one frame, so the press that arrived
// with the landing is drawn, then lands once a frame saw the pointer up.
func (a *App) flushHeldRepaints() {
	at := a.tab()
	if at == nil {
		return
	}
	if at.paneHeld {
		if !at.paneWait {
			at.paneWait = true
		} else if !a.pointerDown {
			at.paneHeld, at.paneWait = false, false
			at.ensureHistorySignals()
			at.publishPaneNow()
		}
	}
	if at.diagnosticsHeld {
		if !at.diagnosticsWait {
			at.diagnosticsWait = true
		} else if !a.pointerDown {
			at.diagnosticsHeld, at.diagnosticsWait = false, false
			at.ensureHistorySignals()
			at.diagnosticsVer.Update(func(v int) int { return v + 1 })
		}
	}
}

// loadReaderDoc reads the picked path's blob, consulting the doc cache.
func (t *workspaceTab) loadReaderDoc(head string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	path := t.selPath
	key := files.Key(head, path)
	if b == nil || path == "" {
		t.mu.Unlock()
		return
	}
	// Claim the busy slot and read the cache in one critical section.
	if t.readerBusy != "" {
		t.mu.Unlock()
		return
	}
	t.readerBusy = key
	doc, cached := t.treeDocs[key]
	t.mu.Unlock()
	defer t.publishPane()

	if !cached {
		// Worktree-first read with HEAD's text as the change-bar base.
		// The two reads are independent; ask for both at once. On a
		// worktree miss HEAD's blob is also the fallback content.
		ctx, cancel := t.readCtx()
		defer cancel()
		loaded, err := t.readReaderDoc(ctx, b, head, path)
		if err != nil {
			t.mu.Lock()
			t.readerBusy = ""
			t.readerFailed = key
			t.endDocWait(key)
			t.mu.Unlock()
			t.repoErr("Cannot read "+path, err)
			return
		}
		doc = loaded
	}
	if t.closed.Load() {
		return // the tab left while the reads ran
	}
	t.mu.Lock()
	if t.treeDocs == nil {
		t.treeDocs = map[string]*files.Doc{}
	}
	t.treeDocs[key] = doc
	t.endDocWait(key)
	// Land only while the aim still holds.
	if t.selPath == path && t.treeHead == head {
		t.readerDoc, t.readerKey, t.readerFailed = doc, key, ""
		t.readerStale = false
	}
	t.readerBusy = ""
	t.mu.Unlock()
}

// readReaderDoc loads one worktree-first doc with HEAD's text as its
// change-bar base and attaches media (a binary gets its hex dump).
func (t *workspaceTab) readReaderDoc(ctx context.Context, b git.RepoBackend, head, path string) (*files.Doc, error) {
	var (
		wt, hd       git.Blob
		wtErr, hdErr error
	)
	var wg sync.WaitGroup
	wg.Go(func() { wt, wtErr = b.ReadBlobAt(ctx, "", path, git.MaxReaderBytes) })
	// An unborn HEAD has no committed side to ask for.
	if head != "" {
		wg.Go(func() { hd, hdErr = b.ReadBlobAt(ctx, "HEAD", path, git.MaxReaderBytes) })
	}
	wg.Wait()
	if wtErr == nil && wt.Missing {
		// The banner already names the path; the detail only says
		// which side missed it.
		switch {
		case head == "":
			wtErr = errors.New("not a file in the worktree")
		case hdErr != nil:
			wtErr = hdErr
		case hd.Missing:
			wtErr = errors.New("not a file in the HEAD tree")
		}
	}
	if wtErr != nil {
		return nil, wtErr
	}
	var doc *files.Doc
	if wt.Missing {
		doc = files.NewDoc(path, head, hd)
	} else {
		doc = files.NewDoc(path, head, wt)
		doc.FromWorktree = true
		// HEAD's text rides along for the gutter; a failure just skips bars.
		// The raw text (line endings included) matches the buffer's own
		// text, so an unchanged file shows no change bar.
		if hdErr == nil && !hd.Missing {
			doc.DiffBase = string(hd.Content)
		}
	}
	// A binary gets its hex dump here, on the loader.
	rawRev := ""
	if wt.Missing {
		rawRev = "HEAD"
	}
	if merr := files.AttachMediaDoc(ctx, b, doc, rawRev); merr != nil {
		return nil, merr
	}
	return doc, nil
}
