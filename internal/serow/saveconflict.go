package serow

// saveconflict.go owns the save baseline's refusal: when another process
// moved a file after the buffer read it, the write stops and this dialog
// asks whether to overwrite, reload the disk copy, or cancel.

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	editorui "github.com/antgroup/hugescm/internal/serow/ui/editor"
)

// saveConflict is one refused write, captured for the dialog. The
// pointer is guarded by App.mu; b is the backend that refused it.
type saveConflict struct {
	b       git.RepoBackend
	ident   string // the code tab; "" for the reader face
	reader  bool
	key     string // the reader key when reader is true
	path    string
	content []byte
	ver     uint64
}

// conflictReload is the disk read's landing, applied on the frame where
// the editor buffer may be reset.
type conflictReload struct {
	sc      saveConflict
	content []byte
	err     error
}

// raiseSaveConflict parks a moved-baseline refusal for the dialog. It
// reports true when the error is a conflict, so the caller skips the
// banner; another conflict already open still counts as handled.
func (a *App) raiseSaveConflict(b git.RepoBackend, ident string, reader bool, key, path string, content []byte, ver uint64, err error) bool {
	if !errors.Is(err, git.ErrFileChanged) {
		return false
	}
	a.mu.Lock()
	if a.saveConflict.pending != nil {
		a.mu.Unlock()
		return true
	}
	a.saveConflict.pending = &saveConflict{
		b: b, ident: ident, reader: reader, key: key, path: path,
		content: append([]byte(nil), content...), ver: ver,
	}
	a.mu.Unlock()
	a.invalidate()
	return true
}

// saveConflictActive reports a dialog holding the save surface.
func (a *App) saveConflictActive() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saveConflictActiveLocked()
}

// saveConflictActiveLocked is the check for callers already holding App.mu.
func (a *App) saveConflictActiveLocked() bool { return a.saveConflict.pending != nil }

// saveConflictDialog draws the refusal and runs the chosen verb. The
// dialog opens only after a conflict lands; the frame sets its flag.
func (a *App) saveConflictDialog() {
	a.mu.Lock()
	sc := a.saveConflict.pending
	a.mu.Unlock()
	if sc == nil {
		a.saveConflict.open.Set(false)
		return
	}
	if !a.saveConflict.open.Peek() {
		a.saveConflict.open.Set(true)
	}
	a.conflictDialog(sc, func(r editorui.ConflictAnswer) {
		a.mu.Lock()
		if a.saveConflict.pending == sc {
			a.saveConflict.pending = nil
		}
		a.mu.Unlock()
		switch r {
		case editorui.ConflictReload:
			go a.reloadConflict(sc)
		case editorui.ConflictOverwrite:
			go a.overwriteConflict(sc)
		}
		a.invalidate()
	})
}

// overwriteConflict forces the captured buffer over the disk copy.
func (a *App) overwriteConflict(sc *saveConflict) {
	var err error
	if sc.b == nil {
		err = writeSimpleFile(sc.path, sc.content, "")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), repoWriteTimeout)
		err = sc.b.WriteFileChecked(ctx, sc.path, sc.content, "")
		cancel()
	}
	if err != nil {
		a.setErr("save: %v", err)
		a.invalidate()
		return
	}
	a.landSavedConflict(sc)
}

// reloadConflict reads the disk copy; the frame resets the buffer.
func (a *App) reloadConflict(sc *saveConflict) {
	var (
		blob git.Blob
		err  error
	)
	if sc.b == nil {
		blob, err = readSimpleFile(sc.path)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), repoReadTimeout)
		blob, err = sc.b.ReadBlobAt(ctx, "", sc.path, git.MaxReaderBytes)
		cancel()
	}
	res := &conflictReload{sc: *sc, content: blob.Content}
	switch {
	case err != nil:
		res.err = err
	case blob.Missing:
		res.err = fmt.Errorf("%s is no longer on disk", sc.path)
	case blob.Binary || blob.Truncated:
		res.err = fmt.Errorf("%s is no longer a text file", sc.path)
	}
	a.mu.Lock()
	a.saveConflict.reload = res
	a.mu.Unlock()
	a.wake()
}

// conflictReloadTick applies a reload landing on the frame, where the
// editor buffer may be reset.
func (a *App) conflictReloadTick() {
	a.mu.Lock()
	res := a.saveConflict.reload
	a.saveConflict.reload = nil
	a.mu.Unlock()
	if res == nil {
		return
	}
	if res.err != nil {
		a.setErr("reload: %v", res.err)
		return
	}
	t := a.tab()
	if t == nil {
		return
	}
	text := string(res.content)
	t.mu.Lock()
	defer t.mu.Unlock()
	if res.sc.reader {
		if t.readerEditor == nil || t.readerListKey != res.sc.key {
			return
		}
		t.readerEditor.Buffer.Reset(text)
		atomic.StoreUint64(&t.readerSavedVer, t.readerEditor.Buffer.Version())
		t.readerBase = git.Stamp(res.content)
		t.readerBaseKey = res.sc.key
	} else {
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if fileTabIdent(ft) != res.sc.ident || ft.ed == nil {
				continue
			}
			ft.ed.Buffer.Reset(text)
			ft.stampSaved(ft.ed.Buffer.Version())
			ft.base = git.Stamp(res.content)
			break
		}
	}
	// The cached doc still holds the pre-reload text; the face rebuilds
	// from the buffer, and a later reader read takes the disk copy.
	t.forgetDoc(files.Key(t.treeHead, res.sc.path))
	a.invalidate()
}

// landSavedConflict marks the seat that still holds the buffer as saved
// after a forced overwrite.
func (a *App) landSavedConflict(sc *saveConflict) {
	t := a.tab()
	if t == nil {
		return
	}
	stamp := git.Stamp(sc.content)
	if sc.reader {
		t.mu.Lock()
		if t.readerListKey == sc.key {
			atomic.StoreUint64(&t.readerSavedVer, sc.ver)
			t.readerBase = stamp
		}
		t.mu.Unlock()
	} else {
		t.finishFileSave(sc.ident, sc.ver, stamp, true)
	}
	t.loadStatus()
	a.invalidate()
}

// noteFileBase seeds a code tab's disk baseline the first time its
// editor exists and the buffer is clean.
func (t *workspaceTab) noteFileBase(ft *fileTab, doc *files.Doc) {
	if t == nil || ft == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if ft.base != "" || ft.ed == nil || doc == nil || ft.dirty() {
		return
	}
	ft.base = doc.Baseline()
}

// noteReaderBase seeds the fallback reader's baseline when its buffer
// first stands for a landed doc and is clean.
func (t *workspaceTab) noteReaderBase(doc *files.Doc) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readerEditor == nil || doc == nil || t.readerListKey == t.readerBaseKey ||
		t.readerEditor.Buffer.Version() != t.readerSavedAt() {
		return
	}
	t.readerBase, t.readerBaseKey = doc.Baseline(), t.readerListKey
}

// diskCheck is one focus check's captured facts.
type diskCheck struct {
	t      *workspaceTab
	b      git.RepoBackend
	path   string
	ident  string
	base   string
	ver    uint64
	clean  bool
	simple bool
}

// captureDiskCheck takes the active code tab's disk baseline; ok false
// means there is nothing to compare.
func (a *App) captureDiskCheck() (diskCheck, bool) {
	if a.saveConflictActive() {
		return diskCheck{}, false
	}
	t := a.tab()
	if t == nil {
		return diskCheck{}, false
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil {
		return diskCheck{}, false
	}
	t.mu.Lock()
	c := diskCheck{
		t: t, b: t.backend, path: ft.path, ident: fileTabIdent(ft),
		base: ft.base, ver: ft.ed.Buffer.Version(), clean: !ft.dirty(), simple: ft.simple,
	}
	saving := ft.saving
	t.mu.Unlock()
	if c.base == "" || (c.b == nil && !c.simple) || saving {
		return diskCheck{}, false
	}
	return c, true
}

// checkActiveDisk compares the visible code tab's disk baseline when the
// window regains focus: a clean buffer takes the disk copy, a dirty one
// asks before anything is overwritten. The version guard keeps an edit
// typed while the read ran from being clobbered.
func (a *App) checkActiveDisk() {
	c, ok := a.captureDiskCheck()
	if !ok {
		return
	}
	t, b, path, ident, base, ver, clean := c.t, c.b, c.path, c.ident, c.base, c.ver, c.clean
	go func() {
		blob, err := readDiskBlob(t, b, path)
		if err != nil || blob.Binary || blob.Truncated {
			return
		}
		stamp := git.MissingStamp
		if !blob.Missing {
			stamp = git.Stamp(blob.Content)
		}
		if stamp == base {
			return
		}
		// The frame may have taken edits since the read started.
		t.mu.Lock()
		cur := t.fileTabByIdent(ident)
		if cur == nil || cur.ed == nil || cur.base != base ||
			cur.ed.Buffer.Version() != ver || cur.saving {
			t.mu.Unlock()
			return
		}
		if blob.Missing {
			a.applyDiskDelete(t, b, ident, path, cur)
			return
		}
		if clean && !cur.dirty() {
			t.mu.Unlock()
			a.applyDiskReload(ident, path, ver, blob.Content)
			return
		}
		content := []byte(bufferString(cur.ed.Buffer))
		ver = cur.ed.Buffer.Version()
		t.mu.Unlock()
		a.raiseSaveConflict(b, ident, false, "", path, content, ver, git.ErrFileChanged)
	}()
}

// readDiskBlob reads the tab's file for the focus check: the repository
// blob, or the plain file for a repo-less simple tab.
func readDiskBlob(t *workspaceTab, b git.RepoBackend, path string) (git.Blob, error) {
	if b == nil {
		return readSimpleFile(path)
	}
	ctx, cancel := t.readCtx()
	defer cancel()
	return b.ReadBlobAt(ctx, "", path, git.MaxReaderBytes)
}

// fileTabByIdent finds the open tab by its stable ident; t.mu is held.
func (t *workspaceTab) fileTabByIdent(ident string) *fileTab {
	for i := range t.openFiles {
		if fileTabIdent(&t.openFiles[i]) == ident {
			return &t.openFiles[i]
		}
	}
	return nil
}

// applyDiskDelete lands a vanished path: the next save recreates it, so
// a clean buffer says the file left while a dirty one asks first. t.mu
// is held and is released here.
func (a *App) applyDiskDelete(t *workspaceTab, b git.RepoBackend, ident, path string, cur *fileTab) {
	wasClean := !cur.dirty()
	content := []byte(bufferString(cur.ed.Buffer))
	curVer := cur.ed.Buffer.Version()
	cur.base = git.MissingStamp
	t.mu.Unlock()
	if wasClean {
		a.toast("error", i18n.Sprintf("%s was deleted on disk", path))
		return
	}
	a.raiseSaveConflict(b, ident, false, "", path, content, curVer, git.ErrFileChanged)
}

// applyDiskReload hands a clean buffer the disk copy; the frame applies
// it. t.mu must already be released.
func (a *App) applyDiskReload(ident, path string, ver uint64, content []byte) {
	a.mu.Lock()
	if a.saveConflict.reload == nil {
		a.saveConflict.reload = &conflictReload{
			sc: saveConflict{ident: ident, path: path, ver: ver}, content: content,
		}
	}
	a.mu.Unlock()
	a.wake()
}
