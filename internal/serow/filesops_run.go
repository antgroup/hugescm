package serow

// filesops_run.go runs the filesystem verbs, the trash probe and the
// frame-side landing that keeps tabs and the tree aimed at the moved path.

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// deleteProbeTick lands the trash probe and opens the confirm.
func (a *App) deleteProbeTick() {
	a.mu.Lock()
	res := a.deleteProbeRes
	a.deleteProbeRes = nil
	a.mu.Unlock()
	if res == nil {
		return
	}
	t := a.tab()
	if t == nil || t.closed.Load() || t.root != res.root {
		return
	}
	a.ensureFileOpsSignals()
	a.deleteToTrash = res.trash
	a.confirmDeletePaths = res.paths
	a.confirmDelete.Set(true)
	a.invalidate()
}

// blockDirty refuses a path-moving verb while a buffer under it holds
// unsaved text, with the offending file named.
func (a *App) blockDirty(t *workspaceTab, p string) bool {
	if t == nil {
		return true
	}
	if bad, ok := t.dirtyUnder(p); ok {
		a.toast("info", i18n.Sprintf("Save changes to %s first", bad))
		return true
	}
	return false
}

// deleteConfirmed carries out the confirmed delete.
func (a *App) deleteConfirmed() {
	t := a.tab()
	paths, trash := a.confirmDeletePaths, a.deleteToTrash
	a.confirmDeletePaths, a.deleteToTrash = nil, false
	if t == nil || t.closed.Load() || len(paths) == 0 {
		return
	}
	for _, p := range paths {
		if a.blockDirty(t, p) {
			return // a save landed while the alert stood open
		}
	}
	a.startDeleteBatch(t, paths, trash)
}

// startDeleteBatch deletes every path off the frame and parks the
// landing: moves carries each removed path as {path, ""}, so a partial
// failure still closes exactly the tabs whose file is gone.
func (a *App) startDeleteBatch(t *workspaceTab, paths []string, trash bool) {
	root := t.root
	if root == "" {
		return
	}
	go func() {
		res := &fileOpResult{kind: fileOpDelete, root: root, trashed: trash}
		for _, p := range paths {
			if err := runFileOp(root, fileOpDelete, p, "", trash); err != nil {
				if res.err == nil {
					res.err = fmt.Errorf("%s: %w", p, err)
				}
				continue
			}
			res.moves = append(res.moves, [2]string{p, ""})
		}
		a.mu.Lock()
		a.fileOpResult = res
		a.mu.Unlock()
		a.wake()
	}()
}

// startFileOp runs one verb off the frame and parks its result.
func (a *App) startFileOp(t *workspaceTab, kind fileOpKind, oldPath, target string, trashed bool) {
	root := t.root
	if root == "" {
		return
	}
	base := oldPath
	if kind == fileOpNewFile || kind == fileOpNewFolder {
		base = a.fileOpBase
	}
	go func() {
		err := runFileOp(root, kind, oldPath, target, trashed)
		a.mu.Lock()
		a.fileOpResult = &fileOpResult{
			kind: kind, root: root, base: base, oldPath: oldPath, target: target,
			trashed: trashed, err: err,
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// runFileOp executes one verb through the fenced worktree root.
func runFileOp(root string, kind fileOpKind, oldPath, target string, trashed bool) error {
	switch kind {
	case fileOpDelete:
		if trashed {
			return worktree.Trash(root, oldPath)
		}
		return worktree.Delete(root, oldPath)
	case fileOpDuplicate:
		r, err := worktree.Open(root)
		if err != nil {
			return err
		}
		defer r.Close() //nolint:errcheck
		return r.Copy(oldPath, target)
	}
	r, err := worktree.Open(root)
	if err != nil {
		return err
	}
	defer r.Close() //nolint:errcheck
	switch kind {
	case fileOpNewFile:
		return r.CreateFile(target)
	case fileOpNewFolder:
		return r.CreateDir(target)
	case fileOpRename:
		return r.Rename(oldPath, target)
	case fileOpMove:
		return r.Move(oldPath, target)
	}
	return errors.New("unknown file action")
}

// ---- the frame's landing ----

// fileOpTick drains a finished operation on the frame: errors return to
// the open dialog (or the banner), successes move the open faces, the
// selection and the tree, then refresh the status and the index.
func (a *App) fileOpTick() {
	a.mu.Lock()
	res := a.fileOpResult
	a.fileOpResult = nil
	a.mu.Unlock()
	if res == nil {
		return
	}
	t := a.tab()
	if t == nil || t.closed.Load() || (res.root != "" && t.root != res.root) {
		return
	}
	// The dialog that asked stays open on failure so the user can fix it.
	if res.err != nil {
		a.fileOpFailed(t, res)
		a.invalidate()
		return
	}
	if a.fileOpOpen.Peek() && a.fileOpKind == res.kind && a.fileOpBase == res.base {
		a.fileOpOpen.Set(false)
		a.fileOpBusy, a.fileOpErr = false, ""
	}
	a.fileOpLanded(t, res)
	t.clearTreeCaches()
	go t.loadStatus()
	a.invalidate()
}

// fileOpFailed returns a failed operation to the open dialog, or the
// banner; a batch that moved some paths before failing still lands those,
// so the open tabs match the disk instead of the old paths.
func (a *App) fileOpFailed(t *workspaceTab, res *fileOpResult) {
	if res.kind == fileOpPaste && len(res.moves) > 0 {
		for _, mv := range res.moves {
			t.remapPaths(mv[0], mv[1])
		}
		t.clearTreeCaches()
		go t.loadStatus()
		a.revealTreePath(t, res.target)
	}
	if res.kind == fileOpDelete && len(res.moves) > 0 {
		// Some deletes landed before one failed; close those faces and
		// let the banner name the path that stayed.
		for _, mv := range res.moves {
			t.remapPaths(mv[0], "")
		}
		t.clearTreeCaches()
		go t.loadStatus()
	}
	if a.fileOpOpen.Peek() && a.fileOpKind == res.kind && a.fileOpBase == res.base {
		a.fileOpErr, a.fileOpBusy = res.err.Error(), false
	} else {
		t.setErr("%s: %v", fileOpVerb(res.kind), res.err)
	}
}

// fileOpLanded applies a successful operation: the faces follow the
// paths and the tree reveals what appeared.
func (a *App) fileOpLanded(t *workspaceTab, res *fileOpResult) {
	switch res.kind {
	case fileOpRename, fileOpMove:
		t.remapPaths(res.oldPath, res.target)
		a.revealTreePath(t, res.target)
	case fileOpDelete:
		// A batch carries its landed paths in moves; the single-verb shape
		// (oldPath, the direct startFileOp callers) still lands here too.
		moves := res.moves
		if len(moves) == 0 && res.oldPath != "" {
			moves = [][2]string{{res.oldPath, ""}}
		}
		for _, mv := range moves {
			t.remapPaths(mv[0], "")
		}
		if res.trashed {
			a.toast("info", deleteToast("Moved", moves, "to Trash"))
		} else {
			a.toast("info", deleteToast("Deleted", moves, ""))
		}
	case fileOpNewFile, fileOpDuplicate:
		a.revealTreePath(t, res.target)
		a.openCodeTab(t, res.target)
	case fileOpNewFolder:
		a.revealTreePath(t, res.target)
	case fileOpPaste:
		for _, mv := range res.moves {
			t.remapPaths(mv[0], mv[1])
		}
		if len(res.moves) > 0 {
			a.toast("info", i18n.Sprintf("Pasted %d item(s) into %s", len(res.moves), dirDisplay(res.target)))
		}
	}
}

// ---- path bookkeeping on the UI thread ----

// dirtyUnder names the first unsaved buffer at p or below it.
func (t *workspaceTab) dirtyUnder(p string) (string, bool) {
	if t == nil || p == "" {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	under := func(q string) bool { return q == p || strings.HasPrefix(q, p+"/") }
	if k := t.readerListKey; k != "" {
		ap := files.KeyPath(k)
		dirty := t.readerEditor != nil && !t.readerEditor.ReadOnly &&
			t.readerEditor.Buffer.Version() != t.readerSavedAt()
		if under(ap) && (dirty || t.readerFlushKey == k) {
			return ap, true
		}
	}
	if t.pendingReaderDraft != nil && under(t.pendingReaderPath) {
		return t.pendingReaderPath, true
	}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind == fileDiff || !under(ft.path) {
			continue
		}
		if ft.dirty() || ft.saving || ft.pendingDraft != nil {
			return ft.path, true
		}
	}
	return "", false
}

// copyTarget names the sibling path a duplicate should take.
func (t *workspaceTab) copyTarget(p string) string {
	dir, name := path.Split(p)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	t.mu.Lock()
	ix := t.treeIndex
	t.mu.Unlock()
	for i := 1; i < 1000; i++ {
		cand := stem + " copy"
		if i > 1 {
			cand = fmt.Sprintf("%s copy %d", stem, i)
		}
		full := dir + cand + ext
		if ix != nil && ix.Has(full) {
			continue
		}
		if ix == nil && i > 1 {
			break // no index: one guess, the verb reports a collision
		}
		return full
	}
	return ""
}

// remapPaths moves every open face from old to dst after a rename or
// move; dst == "" is the delete shape and drops the faces instead.
// Dirty buffers were refused before the verb ran, so code tabs drop
// their editor and re-read from the new path; diff tabs under the old
// path close, because their side keys named the old status.
func (t *workspaceTab) remapPaths(old, dst string) {
	if t == nil || old == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	drop := dst == "" // a deleted path has no destination: its tabs close
	remap := func(p string) (string, bool) {
		if p == old {
			return dst, true
		}
		if strings.HasPrefix(p, old+"/") {
			return dst + p[len(old):], true
		}
		return p, false
	}
	t.remapSelection(old, remap, drop)
	t.remapTabs(remap, drop)
}

// remapSelection moves the Files and Changes selections, the file
// history aim, the visit stack and the open tree folders with a rename;
// drop clears or closes what a delete leaves behind.
func (t *workspaceTab) remapSelection(old string, remap func(string) (string, bool), drop bool) {
	if p, ok := remap(t.selPath); ok {
		if drop {
			t.selPath = ""
		} else {
			t.selPath = p
		}
	}
	remapChoice(t.filesSel, remap, drop)
	if anchor := t.filesAnchor.Peek(); anchor != "" {
		if p, ok := remap(anchor); ok {
			if drop {
				t.filesAnchor.Set("")
			} else {
				t.filesAnchor.Set(p)
			}
		}
	}
	if p, ok := remap(t.fileHistPath); ok {
		if drop {
			t.fileHistPath = ""
		} else {
			t.fileHistPath = p
		}
		t.fileHistSel, t.fileHistPatchOpen = "", false
	}
	if p, ok := remap(t.readerFlushedPath); ok {
		t.readerFlushedPath = p
	}
	if p, ok := remap(t.pendingReaderPath); ok {
		t.pendingReaderPath = p
	}
	// The visit stack follows a rename and drops a deleted path.
	if drop {
		t.nav.removeUnder(old)
	} else {
		t.nav.relocate(func(p string) string {
			if next, ok := remap(p); ok {
				return next
			}
			return p
		})
	}
	t.treeOpenDirs = remapOpenDirs(t.treeOpenDirs, remap)
}

// remapChoice rewrites a multi-row choice; drop leaves the deleted
// paths out of it.
func remapChoice(sel *ui.Set[string], remap func(string) (string, bool), drop bool) {
	if sel == nil || sel.PeekLen() == 0 {
		return
	}
	next := make([]string, 0, sel.PeekLen())
	for _, p := range sel.PeekKeys() {
		np, ok := remap(p)
		if !ok {
			next = append(next, p)
			continue
		}
		if !drop {
			next = append(next, np)
		}
	}
	sel.Replace(next...)
}

// remapOpenDirs rewrites the tree's expanded folders.
func remapOpenDirs(dirs map[string]bool, remap func(string) (string, bool)) map[string]bool {
	if len(dirs) == 0 {
		return dirs
	}
	next := make(map[string]bool, len(dirs))
	for dir, open := range dirs {
		if remapped, ok := remap(dir); ok {
			if remapped != "" {
				next[remapped] = open
			}
			continue
		}
		next[dir] = open
	}
	return next
}

// remapTabs rewrites the file tab set after a rename or move: a code
// tab follows its path and re-reads, a diff tab under the old path
// closes, and drop closes instead of moves. The reader face aimed at the
// old path resets too; clearTreeCaches re-reads it from the new one.
func (t *workspaceTab) remapTabs(remap func(string) (string, bool), drop bool) {
	oldActive := t.activeFile
	kept := t.openFiles[:0]
	newActive, survived := -1, false
	for i := range t.openFiles {
		ft := t.openFiles[i]
		active := i == oldActive
		if ft.kind == fileDiff {
			if ft.group {
				// A group tab follows its current file and its folder scope;
				// the set itself is recomputed from the status next frame.
				if p, ok := remap(diffPathOf(ft.path)); ok && ft.path != "" {
					if drop {
						ft.path, ft.groupIndex = "", 0
					} else {
						ft.path = ft.diffMode.key(p)
					}
				}
				if ft.groupPrefix != "" {
					if p, ok := remap(ft.groupPrefix); ok {
						if drop {
							ft.groupPrefix = ""
						} else {
							ft.groupPrefix = p
						}
					}
				}
			} else if _, ok := remap(diffPathOf(ft.path)); ok {
				continue // the old path's diff no longer describes the file
			}
		} else if p, ok := remap(ft.path); ok {
			if drop {
				// A deleted file (or a file under a deleted directory) has
				// no seat to keep; leaving ft.path="" made a ghost tab.
				continue
			}
			ft.path = p
			ft.ed, ft.edKey, ft.base = nil, "", ""
			ft.pendingDraft, ft.pendingBase, ft.draftCaret = nil, "", nil
			ft.pendingGoto = nil
		}
		if active {
			newActive, survived = len(kept), true
		}
		kept = append(kept, ft)
	}
	t.openFiles = kept
	switch {
	case !survived && len(kept) == 0:
		t.activeFile = -1
	case !survived:
		t.activeFile = min(max(oldActive, 0), len(kept)-1)
	default:
		t.activeFile = newActive
	}
	// The reader face aimed at the old path resets; clearTreeCaches
	// re-reads it from the new one.
	if t.readerListKey != "" {
		if _, ok := remap(files.KeyPath(t.readerListKey)); ok {
			t.readerEditor, t.readerListKey, t.readerBase, t.readerBaseKey = nil, "", "", ""
		}
	}
}

// revealTreePath opens every ancestor of p so the new row shows.
func (a *App) revealTreePath(t *workspaceTab, p string) {
	if t == nil || p == "" {
		return
	}
	segs := strings.Split(p, "/")
	for i := 1; i < len(segs); i++ {
		t.treeSetOpen(strings.Join(segs[:i], "/"), true)
	}
	a.invalidate()
}

// deleteToast names a delete landing: the single path, or the count.
func deleteToast(verb string, moves [][2]string, tail string) string {
	if len(moves) == 1 {
		if tail == "" {
			return verb + ": " + moves[0][0]
		}
		return verb + " " + tail + ": " + moves[0][0]
	}
	where := ""
	if tail != "" {
		where = " " + tail
	}
	return fmt.Sprintf("%s %d items%s", verb, len(moves), where)
}
