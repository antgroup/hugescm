package serow

// unsaved.go is the app-level unsaved-edits gate: window close and
// repository switches ask before dirty editor buffers leave the window
// without reaching disk. A file tab's own close keeps its three-way
// dialog in filetab.go.

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// unsavedActionKind names what the gate guards.
type unsavedActionKind uint8

const (
	unsavedNone unsavedActionKind = iota
	unsavedQuit
	unsavedOpen
)

// unsavedResult is the save-all writer's landing, drained on the frame.
type unsavedResult struct {
	err error
}

// unsavedFile is one dirty buffer captured for the save-all path.
type unsavedFile struct {
	tab     *workspaceTab
	backend git.RepoBackend
	path    string
	content []byte
	ver     uint64
	base    string
	// ident names the code tab; "" marks the fallback reader face.
	ident  string
	reader bool
	// key is the reader key when reader is true.
	key string
	// claim takes the write slot; nil means the seat has none (the
	// fallback reader face).
	claim func() bool
	// apply stamps the snapshot's version on the seat that still holds
	// the buffer, so edits typed during the write stay dirty.
	apply func(ok bool)
}

// unsavedFiles snapshots every dirty editor buffer across the tab set.
func (a *App) unsavedFiles() []unsavedFile {
	var out []unsavedFile
	for _, t := range a.tabsSnapshot() {
		if t == nil || t.closed.Load() {
			continue
		}
		t.mu.Lock()
		b := t.backend
		codePaths := map[string]bool{}
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if ft.kind != fileCode || ft.saving || !ft.dirty() {
				continue
			}
			codePaths[ft.path] = true
			if ft.pendingDraft != nil {
				out = append(out, unsavedPendingFile(t, b, ft))
				continue
			}
			out = append(out, unsavedOpenFile(t, b, ft))
		}
		// The Files reader's fallback face shares one buffer per tab. A
		// code tab already owns the same path's save, so the reader stays
		// out of the write set — two buffers must never race on one file.
		if t.readerUnsaved(codePaths) {
			out = append(out, unsavedReaderFile(t, b))
		}
		t.mu.Unlock()
	}
	return out
}

// readerUnsaved reports whether the reader's fallback buffer needs saving.
func (t *workspaceTab) readerUnsaved(codePaths map[string]bool) bool {
	return t.readerEditor != nil && !t.readerEditor.ReadOnly && t.readerListKey != "" &&
		t.selPath != "" && !codePaths[t.selPath] &&
		t.readerEditor.Buffer.Version() != t.readerSavedAt()
}

// unsavedPendingFile captures a crash draft that has no editor yet.
func unsavedPendingFile(t *workspaceTab, b git.RepoBackend, ft *fileTab) unsavedFile {
	// A crash draft with no editor yet: write its text directly.
	ident := fileTabIdent(ft)
	content := []byte(*ft.pendingDraft)
	base := ft.pendingBase
	stamp := git.Stamp(content)
	return unsavedFile{
		tab: t, backend: b, path: ft.path,
		content: content, ver: 0, base: base, ident: ident,
		claim: func() bool { return t.claimFileSave(ident) },
		apply: func(ok bool) {
			t.finishFileSave(ident, 0, stamp, ok)
			if !ok {
				return
			}
			t.mu.Lock()
			for i := range t.openFiles {
				if fileTabIdent(&t.openFiles[i]) != ident {
					continue
				}
				t.openFiles[i].pendingDraft = nil
				t.openFiles[i].pendingBase = ""
				t.openFiles[i].base = stamp
				break
			}
			t.mu.Unlock()
		},
	}
}

// unsavedOpenFile captures one dirty code tab's buffer.
func unsavedOpenFile(t *workspaceTab, b git.RepoBackend, ft *fileTab) unsavedFile {
	snap := ft.ed.Buffer.Snapshot()
	ident, ver := fileTabIdent(ft), snap.Version()
	content := bufferBytes(snap)
	stamp := git.Stamp(content)
	return unsavedFile{
		tab: t, backend: b, path: ft.path,
		content: content, ver: ver, base: ft.base, ident: ident,
		claim: func() bool { return t.claimFileSave(ident) },
		apply: func(ok bool) { t.finishFileSave(ident, ver, stamp, ok) },
	}
}

// unsavedReaderFile captures the Files reader's dirty fallback buffer.
func unsavedReaderFile(t *workspaceTab, b git.RepoBackend) unsavedFile {
	st, key := t.readerEditor, t.readerListKey
	snap := st.Buffer.Snapshot()
	ver := snap.Version()
	content := bufferBytes(snap)
	stamp := git.Stamp(content)
	base := t.readerBase
	return unsavedFile{
		tab: t, backend: b, path: t.selPath,
		content: content, ver: ver, base: base, reader: true, key: key,
		apply: func(ok bool) {
			if !ok {
				return
			}
			t.mu.Lock()
			if t.readerEditor == st && t.readerListKey == key {
				atomic.StoreUint64(&t.readerSavedVer, ver)
				t.readerBase = stamp
			}
			t.mu.Unlock()
		},
	}
}

// askUnsaved parks an action behind the dialog.
func (a *App) askUnsaved(action unsavedActionKind, repo string) bool {
	files := a.unsavedFiles()
	if len(files) == 0 {
		return false
	}
	a.mu.Lock()
	if a.unsavedConfirm.Peek() || a.unsavedBusy {
		a.mu.Unlock()
		return true // one dialog at a time
	}
	a.unsavedAction, a.unsavedRepo, a.unsavedN = action, repo, len(files)
	a.unsavedConfirm.Set(true)
	a.mu.Unlock()
	a.invalidate()
	return true
}

// unsavedGuard answers whether an action must wait for the dialog.
func (a *App) unsavedGuard(action unsavedActionKind, repo string) bool {
	a.mu.Lock()
	proceed := a.unsavedProceed
	if proceed {
		a.unsavedProceed = false
	}
	busy, dialog := a.unsavedBusy, a.unsavedConfirm.Peek()
	a.mu.Unlock()
	if proceed {
		return false
	}
	if busy || dialog || a.confirm.dirty.Peek() || a.saveConflictActive() {
		return true
	}
	if len(a.unsavedFiles()) == 0 {
		return false
	}
	a.askUnsaved(action, repo)
	return true
}

// shouldBlockClose is the main window's OnClose hook.
func (a *App) shouldBlockClose() bool { return a.unsavedGuard(unsavedQuit, "") }

// unsavedCancel drops the parked action (Cancel or Escape).
func (a *App) unsavedCancel() {
	a.mu.Lock()
	a.unsavedAction, a.unsavedRepo, a.unsavedN = unsavedNone, "", 0
	// A canceled repository switch also drops its requested view: the next
	// manual open must not land on the form the hand-off asked for.
	a.pendingViewSet = false
	a.mu.Unlock()
}

// unsavedAnswered handles the dialog's answer: 1 discards the buffers,
// 2 saves them all first. Cancel is handled by unsavedCancel.
func (a *App) unsavedAnswered(answer int) {
	if answer == 1 {
		// Discard means the drafts must not come back on the next start.
		a.discardDrafts()
		// Keep the parked action: unsavedTick runs it on the next frame.
		a.mu.Lock()
		a.unsavedProceed = true
		a.mu.Unlock()
		a.invalidate()
		return
	}
	if answer != 2 {
		a.unsavedCancel()
		return
	}
	// A save-all has no path to write an untitled buffer to, so ask for
	// one first; a canceled chooser aborts the save and keeps the dialog.
	if !a.adoptUntitledForSave() {
		return
	}
	files := a.unsavedFiles()
	if len(files) == 0 {
		a.unsavedAnswered(1)
		return
	}
	a.mu.Lock()
	a.unsavedBusy = true
	a.mu.Unlock()
	a.invalidate()
	go func() {
		var firstErr error
		for _, f := range files {
			if f.claim != nil && !f.claim() {
				continue // a write was already in flight; the frame re-asks
			}
			var err error
			if f.backend == nil {
				// A simple face outside any repository writes the disk itself.
				err = writeSimpleFile(f.path, f.content, f.base)
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), repoWriteTimeout)
				err = f.backend.WriteFileChecked(ctx, f.path, f.content, f.base)
				cancel()
			}
			f.apply(err == nil)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if errors.Is(err, git.ErrFileChanged) {
					a.raiseSaveConflict(f.backend, f.ident, f.reader, f.key, f.path, f.content, f.ver, err)
					break // one conflict at a time; the rest stay dirty
				}
			}
		}
		a.mu.Lock()
		a.unsavedBusy = false
		a.unsavedResult = &unsavedResult{err: firstErr}
		a.mu.Unlock()
		a.wake()
	}()
}

// unsavedTick drains the writer's landing and runs the parked action on
// the frame, where mutating the tab set is safe.
func (a *App) unsavedTick() {
	a.mu.Lock()
	busy, res := a.unsavedBusy, a.unsavedResult
	if res != nil {
		a.unsavedResult = nil
	}
	proceed := a.unsavedProceed && !busy
	a.mu.Unlock()
	if busy {
		return
	}
	if res != nil {
		if res.err != nil {
			a.setErr("save: %v", res.err)
			if errors.Is(res.err, git.ErrFileChanged) {
				// The conflict dialog owns the next move; re-asking the
				// save-all now would only fail the same file again.
				a.invalidate()
				return
			}
			n := len(a.unsavedFiles())
			a.mu.Lock()
			a.unsavedN = n
			a.unsavedConfirm.Set(true)
			a.mu.Unlock()
			a.invalidate()
			return
		}
		if n := len(a.unsavedFiles()); n > 0 {
			// Edits typed while saving: ask again, never leave silently.
			a.mu.Lock()
			a.unsavedN = n
			a.unsavedConfirm.Set(true)
			a.mu.Unlock()
			a.invalidate()
			return
		}
		a.mu.Lock()
		a.unsavedProceed = true
		a.mu.Unlock()
		a.invalidate()
		return
	}
	if !proceed {
		return
	}
	a.mu.Lock()
	action, repo := a.unsavedAction, a.unsavedRepo
	win := a.mainWin
	if action == unsavedNone {
		// A close already posted: leave the bypass for shouldBlockClose,
		// which consumes it.
		a.mu.Unlock()
		return
	}
	a.unsavedAction, a.unsavedRepo = unsavedNone, ""
	a.quitDone = action == unsavedQuit
	// The quit keeps unsavedProceed set: shouldBlockClose consumes it, or
	// a discard would re-open the very dialog the user just answered.
	if action != unsavedQuit || win == nil {
		a.unsavedProceed = false
	}
	a.mu.Unlock()
	switch action {
	case unsavedQuit:
		if win != nil {
			win.Close()
		}
	case unsavedOpen:
		a.requestOpenTabNow(repo)
	}
}
