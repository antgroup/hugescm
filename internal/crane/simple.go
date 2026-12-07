package crane

// simple.go is the editor form for files outside any repository: one
// absolute path, one editable buffer, no language server, diff or blame.
// The save path keeps the same three-way conflict dialog as a repository
// tab, with the disk stamp as the baseline.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// simpleHead is the synthetic head key of a simple face; it never matches
// a commit, so repository lanes never claim the tab.
const simpleHead = "simple"

// openSimpleTab opens abs as an editable tab on a detached workspace.
func (a *App) openSimpleTab(t *workspaceTab, abs string) *fileTab {
	if t == nil || abs == "" {
		return nil
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == abs {
			a.activateFileTab(t, i)
			return &t.openFiles[i]
		}
	}
	t.openFiles = append(t.openFiles, fileTab{
		kind: fileCode, path: abs, simple: true, focusEd: true,
	})
	i := len(t.openFiles) - 1
	a.ensureSimpleDoc(&t.openFiles[i])
	a.activateFileTab(t, i)
	return &t.openFiles[i]
}

// openUntitledTab appends an empty, unsaved buffer. The tab keeps its
// synthetic ident until a Save As adopts a path, so the tab strip, the
// dirty gate and the save slot all have one stable key meanwhile.
func (a *App) openUntitledTab(t *workspaceTab) *fileTab {
	if t == nil {
		return nil
	}
	t.untitledSeq++
	id := fmt.Sprintf("untitled:%d", t.untitledSeq)
	buf := editor.NewBuffer("")
	ft := fileTab{
		kind: fileCode, simple: true, untitled: id, focusEd: true,
		ed: &editor.State{Buffer: buf}, edKey: files.Key("", id),
	}
	ft.stampSaved(buf.Version()) // an untouched buffer is clean
	t.openFiles = append(t.openFiles, ft)
	a.activateFileTab(t, len(t.openFiles)-1)
	return &t.openFiles[len(t.openFiles)-1]
}

// saveDialog is the Save As chooser; tests replace it.
var saveDialog = mygo.Dialog.Save

// prepareUntitledSave asks where an untitled buffer should live and
// adopts the answer. false means the user canceled; the buffer stays
// untitled and dirty.
func (a *App) prepareUntitledSave(t *workspaceTab, ft *fileTab) bool {
	if ft == nil || ft.untitled == "" || ft.ed == nil {
		return false
	}
	def := "Untitled.txt"
	if wd, err := os.Getwd(); err == nil {
		def = filepath.Join(wd, def)
	}
	path, err := saveDialog(mygo.SaveDialogOptions{
		Parent: a.mainWin, Title: i18n.T("Save As"), DefaultPath: def,
		ButtonLabel: i18n.T("Save"),
	})
	if err != nil || path == "" {
		return false
	}
	if abs, aerr := filepath.Abs(path); aerr == nil {
		path = abs
	}
	content := bufferBytes(ft.ed.Buffer.Snapshot())
	ft.untitled = ""
	ft.path = path
	ft.simple = true
	ft.simpleErr = ""
	ft.simpleDoc = files.NewDoc(path, simpleHead, content, false, false, int64(len(content)))
	ft.edKey = files.Key(simpleHead, path)
	if t != nil {
		t.mu.Lock()
		ft.base = "" // the chooser already answered any overwrite
		t.mu.Unlock()
	}
	if a.mainWin != nil {
		a.mainWin.SetTitle(filepath.Base(path) + " — Crane")
	}
	a.invalidate()
	return true
}

// saveUntitledTab is the save chord's untitled path: ask for a name,
// then write through the simple face's atomic writer.
func (a *App) saveUntitledTab(t *workspaceTab, ft *fileTab, onSaved func()) {
	if !a.prepareUntitledSave(t, ft) {
		return
	}
	a.saveSimpleTabForced(t, ft, onSaved, true)
}

// adoptUntitledForSave asks every dirty untitled buffer for a path
// before a save-all runs. false means a chooser was canceled, so the
// caller must abort the save and leave the buffers dirty.
func (a *App) adoptUntitledForSave() bool {
	for _, t := range a.tabsSnapshot() {
		if t == nil || t.closed.Load() {
			continue
		}
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if ft.untitled == "" || !ft.dirty() {
				continue
			}
			if !a.prepareUntitledSave(t, ft) {
				return false
			}
		}
	}
	return true
}

// untitledTabBody renders the blank editor before it has a path.
func (a *App) untitledTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, nil, views.Params{
			Path: ft.untitled, Head: "",
			EdState: &ft.ed, EdKey: &ft.edKey, Saved: &ft.savedVer, Focus: &ft.focusEd,
		}, a.filesChrome(c, t, tk, sz), tk, sz)
	})
}

// ensureSimpleDoc reads the file once and seeds the save baseline. The
// editor itself is built from the doc by DocView, so line endings and the
// final newline survive unchanged.
func (a *App) ensureSimpleDoc(ft *fileTab) {
	if ft == nil || !ft.simple || ft.untitled != "" || ft.simpleDoc != nil {
		return
	}
	info, err := os.Stat(ft.path)
	if err != nil {
		ft.simpleErr = err.Error()
		return
	}
	if info.IsDir() {
		ft.simpleErr = ft.path + " is a directory"
		return
	}
	if info.Size() > git.MaxReaderBytes {
		ft.simpleErr = i18n.Sprintf("%s is %s — too large to edit", ft.path, files.HumanSize(info.Size()))
		return
	}
	content, err := os.ReadFile(ft.path)
	if err != nil {
		ft.simpleErr = err.Error()
		return
	}
	binary := bytes.IndexByte(content, 0) >= 0
	ft.simpleDoc = files.NewDoc(ft.path, simpleHead, content, binary, false, info.Size())
	ft.base = ft.simpleDoc.Stamp
	ft.edKey = files.Key(simpleHead, ft.path)
	ft.simpleErr = ""
}

// simpleTabBody renders the editable face: the reader editor without the
// language-server hooks or the repository chrome.
func (a *App) simpleTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	if ft.untitled != "" {
		a.untitledTabBody(c, t, ft, tk, sz)
		return
	}
	a.ensureSimpleDoc(ft)
	if ft.simpleErr != "" {
		a.workPane(c, tk, sz, "reader pane", func() {
			views.Banner(c, "Could not open "+filepath.Base(ft.path), ft.simpleErr, tk, sz)
		})
		return
	}
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, ft.simpleDoc, views.Params{
			Path: ft.path, Head: simpleHead,
			EdState: &ft.ed, EdKey: &ft.edKey, Saved: &ft.savedVer, Focus: &ft.focusEd,
		}, a.filesChrome(c, t, tk, sz), tk, sz)
	})
}

// saveSimpleTab writes a simple editor buffer off the frame. onSaved runs
// after the baseline moved, for paths that must wait for the clean tab.
func (a *App) saveSimpleTab(t *workspaceTab, ft *fileTab, onSaved func()) {
	a.saveSimpleTabForced(t, ft, onSaved, false)
}

// saveSimpleTabForced is saveSimpleTab with an overwrite gate: force
// skips the "nothing to write" short-circuit for a Save As that must
// create the file even when the buffer was never edited.
func (a *App) saveSimpleTabForced(t *workspaceTab, ft *fileTab, onSaved func(), force bool) {
	if ft == nil || ft.ed == nil || ft.ed.ReadOnly || (!force && !ft.dirty()) {
		return
	}
	ident := fileTabIdent(ft)
	path, content, ver, base, ok := t.beginFileSave(ft)
	if !ok {
		return
	}
	go func() {
		err := writeSimpleFile(path, content, base)
		if err != nil {
			t.finishFileSave(ident, ver, "", false)
			if a.raiseSaveConflict(nil, ident, false, "", path, content, ver, err) {
				return
			}
			a.setErr("save: %v", err)
		} else {
			t.finishFileSave(ident, ver, git.Stamp(content), true)
			if onSaved != nil {
				onSaved()
			}
		}
		a.invalidate()
	}()
}

// writeSimpleFile writes content over path atomically (same-directory
// temp file then rename). A non-empty base refuses the write when the
// disk copy moved; missingStamp means the file is expected to be absent.
func writeSimpleFile(path string, content []byte, base string) error {
	mode := os.FileMode(0o644)
	diskStamp := git.MissingStamp
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return fmt.Errorf("%s is a directory", path)
		}
		mode = info.Mode().Perm()
		// Stream the baseline hash: the file may have been replaced with
		// something far larger since the buffer read it.
		if diskStamp, err = git.StampFile(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if base != "" && diskStamp != base {
		return fmt.Errorf("%w: %s", git.ErrFileChanged, path)
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".crane-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // a no-op once the rename lands
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// readSimpleFile is the conflict dialog's disk read for a simple tab.
// The read is bounded: the file may have grown past the reader's cap
// since the buffer loaded it, and only the truncated flag matters then.
func readSimpleFile(path string) (content []byte, missing, binary, truncated bool, err error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, true, false, false, nil
	}
	if err != nil {
		return nil, false, false, false, err
	}
	if info.IsDir() {
		return nil, false, false, false, fmt.Errorf("%s is a directory", path)
	}
	if info.Size() > git.MaxReaderBytes {
		return nil, false, false, true, nil
	}
	content, err = os.ReadFile(path)
	if err != nil {
		return nil, false, false, false, err
	}
	return content, false, bytes.IndexByte(content, 0) >= 0, false, nil
}
