package crane

// saveconflict.go owns the save baseline's refusal: when another process
// moved a file after the buffer read it, the write stops and this dialog
// asks whether to overwrite, reload the disk copy, or cancel.

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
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
	if a.saveConflict != nil {
		a.mu.Unlock()
		return true
	}
	a.saveConflict = &saveConflict{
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
func (a *App) saveConflictActiveLocked() bool { return a.saveConflict != nil }

// saveConflictDialog draws the refusal and runs the chosen verb. The
// dialog opens only after a conflict lands; the frame sets its flag.
func (a *App) saveConflictDialog(c *ui.Context) {
	a.mu.Lock()
	sc := a.saveConflict
	a.mu.Unlock()
	if sc == nil {
		a.saveConflictOpen = false
		return
	}
	if !a.saveConflictOpen {
		a.saveConflictOpen = true
	}
	r := a.conflictDialog(c, sc.path)
	if r == -1 {
		return // still open
	}
	a.mu.Lock()
	if a.saveConflict == sc {
		a.saveConflict = nil
	}
	a.mu.Unlock()
	switch r {
	case 1:
		go a.reloadConflict(sc)
	case 2:
		go a.overwriteConflict(sc)
	}
	a.invalidate()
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
		content                []byte
		missing, binary, trunc bool
		err                    error
	)
	if sc.b == nil {
		content, missing, binary, trunc, err = readSimpleFile(sc.path)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), repoReadTimeout)
		content, missing, binary, trunc, _, err = sc.b.ReadBlobAt(ctx, "", sc.path, git.MaxReaderBytes)
		cancel()
	}
	res := &conflictReload{sc: *sc, content: content}
	switch {
	case err != nil:
		res.err = err
	case missing:
		res.err = fmt.Errorf("%s is no longer on disk", sc.path)
	case binary || trunc:
		res.err = fmt.Errorf("%s is no longer a text file", sc.path)
	}
	a.mu.Lock()
	a.conflictReload = res
	a.mu.Unlock()
	a.invalidate()
}

// conflictReloadTick applies a reload landing on the frame, where the
// editor buffer may be reset.
func (a *App) conflictReloadTick() {
	a.mu.Lock()
	res := a.conflictReload
	a.conflictReload = nil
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

// checkActiveDisk compares the visible code tab's disk baseline when the
// window regains focus: a clean buffer takes the disk copy, a dirty one
// asks before anything is overwritten. The version guard keeps an edit
// typed while the read ran from being clobbered.
func (a *App) checkActiveDisk() {
	if a.saveConflictActive() {
		return
	}
	t := a.tab()
	if t == nil {
		return
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil {
		return
	}
	t.mu.Lock()
	base, path, ident, b := ft.base, ft.path, fileTabIdent(ft), t.backend
	simple := ft.simple
	ver := ft.ed.Buffer.Version()
	clean := !ft.dirty()
	saving := ft.saving
	t.mu.Unlock()
	if base == "" || (b == nil && !simple) || saving {
		return
	}
	go func() {
		var (
			disk                []byte
			missing, bin, trunc bool
			err                 error
		)
		if b == nil {
			disk, missing, bin, trunc, err = readSimpleFile(path)
		} else {
			ctx, cancel := t.readCtx()
			disk, missing, bin, trunc, _, err = b.ReadBlobAt(ctx, "", path, git.MaxReaderBytes)
			cancel()
		}
		if err != nil || bin || trunc {
			return
		}
		stamp := git.MissingStamp
		if !missing {
			stamp = git.Stamp(disk)
		}
		if stamp == base {
			return
		}
		// The frame may have taken edits since the read started.
		t.mu.Lock()
		var cur *fileTab
		for i := range t.openFiles {
			if fileTabIdent(&t.openFiles[i]) == ident {
				cur = &t.openFiles[i]
				break
			}
		}
		if cur == nil || cur.ed == nil || cur.base != base ||
			cur.ed.Buffer.Version() != ver || cur.saving {
			t.mu.Unlock()
			return
		}
		if missing {
			wasClean := !cur.dirty()
			content := []byte(bufferString(cur.ed.Buffer))
			curVer := cur.ed.Buffer.Version()
			// The path is gone; the next save creates it rather than
			// asking about a baseline that no longer exists.
			cur.base = git.MissingStamp
			t.mu.Unlock()
			if wasClean {
				a.toast("error", i18n.Sprintf("%s was deleted on disk", path))
			} else {
				a.raiseSaveConflict(b, ident, false, "", path, content, curVer, git.ErrFileChanged)
			}
			return
		}
		if clean && !cur.dirty() {
			t.mu.Unlock()
			a.mu.Lock()
			if a.conflictReload == nil {
				a.conflictReload = &conflictReload{
					sc: saveConflict{ident: ident, path: path, ver: ver}, content: disk,
				}
			}
			a.mu.Unlock()
			a.invalidate()
			return
		}
		content := []byte(bufferString(cur.ed.Buffer))
		ver = cur.ed.Buffer.Version()
		t.mu.Unlock()
		a.raiseSaveConflict(b, ident, false, "", path, content, ver, git.ErrFileChanged)
	}()
}
