package crane

// filesops.go owns the Files view's file operations: the name/path
// dialog, the row and header menus' verbs, the destructive delete
// confirm, and the frame-side landing that keeps open tabs and the
// selection aimed at the moved path. The filesystem verbs themselves
// live in internal/crane/worktree; this file owns the UI contract.

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/worktree"
	"github.com/egoist/mygo/ui"
)

// fileOpKind names the dialog's verb.
type fileOpKind uint8

const (
	fileOpNone fileOpKind = iota
	fileOpNewFile
	fileOpNewFolder
	fileOpRename
	fileOpMove
	fileOpDuplicate
	fileOpDelete
	fileOpPaste
)

// fileOpsState is the Files view's operation state. The dialog scalars
// are UI-thread only; fileOpResult is parked by the worker and drained
// on the frame (guarded by App.mu).
type fileOpsState struct {
	fileOpOpen bool
	fileOpKind fileOpKind
	fileOpBase string // rename/move: the source; new: the destination directory
	fileOpText string // the name or path being typed
	fileOpErr  string
	fileOpBusy bool

	confirmDelete     bool
	confirmDeletePath string
	deleteToTrash     bool

	fileOpResult *fileOpResult
}

// fileOpResult is one finished operation, applied on the next frame.
type fileOpResult struct {
	kind    fileOpKind
	root    string // the repository the verb was started on
	base    string // what the dialog was opened on, for matching
	oldPath string
	target  string
	moves   [][2]string // paste: each source -> destination
	trashed bool
	err     error
}

// ---- the menus' verbs ----

// askNewFile opens the create dialog under base (a directory path, ""
// for the repository root).
func (a *App) askNewFile(t *workspaceTab, base string) {
	a.openFileOpDialog(fileOpNewFile, base, "")
}

// askNewFolder opens the create-directory dialog under base.
func (a *App) askNewFolder(t *workspaceTab, base string) {
	a.openFileOpDialog(fileOpNewFolder, base, "")
}

// askRename opens the rename dialog on path, prefilled with its name.
func (a *App) askRename(t *workspaceTab, p string) {
	if a.blockDirty(t, p) {
		return
	}
	a.openFileOpDialog(fileOpRename, p, path.Base(p))
}

// askMove opens the move dialog on path, prefilled with its relative
// path.
func (a *App) askMove(t *workspaceTab, p string) {
	if a.blockDirty(t, p) {
		return
	}
	a.openFileOpDialog(fileOpMove, p, p)
}

func (a *App) openFileOpDialog(kind fileOpKind, base, text string) {
	a.fileOpKind, a.fileOpBase = kind, base
	a.fileOpText, a.fileOpErr, a.fileOpBusy = text, "", false
	a.fileOpOpen = true
	a.invalidate()
}

// askDuplicate copies path to a sibling " copy" name without a dialog.
func (a *App) askDuplicate(t *workspaceTab, p string) {
	if t == nil || a.blockDirty(t, p) {
		return
	}
	target := t.copyTarget(p)
	if target == "" {
		a.toast("error", "Could not find a free copy name for "+p)
		return
	}
	a.startFileOp(t, fileOpDuplicate, p, target, false)
}

// askDelete opens the destructive confirm; the trash verb is chosen
// from what this platform can actually do for this path.
func (a *App) askDelete(t *workspaceTab, p string) {
	if t == nil || a.blockDirty(t, p) {
		return
	}
	root := a.repoRoot()
	if root == "" {
		return
	}
	a.deleteToTrash = worktree.TrashAvailable(root, p)
	a.confirmDeletePath = p
	a.confirmDelete = true
	a.invalidate()
}

// blockDirty refuses a path-moving verb while a buffer under it holds
// unsaved text, with the offending file named.
func (a *App) blockDirty(t *workspaceTab, p string) bool {
	if t == nil {
		return true
	}
	if bad, ok := t.dirtyUnder(p); ok {
		a.toast("info", "Save changes to "+bad+" first")
		return true
	}
	return false
}

// deleteConfirmed carries out the confirmed delete.
func (a *App) deleteConfirmed() {
	t := a.tab()
	p, trash := a.confirmDeletePath, a.deleteToTrash
	a.confirmDeletePath, a.deleteToTrash = "", false
	if t == nil || t.closed.Load() || p == "" {
		return
	}
	if a.blockDirty(t, p) {
		return // a save landed while the alert stood open
	}
	a.startFileOp(t, fileOpDelete, p, "", trash)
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
		a.invalidate()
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
		defer r.Close() // nolint
		return r.Copy(oldPath, target)
	}
	r, err := worktree.Open(root)
	if err != nil {
		return err
	}
	defer r.Close() // nolint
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
		if res.kind == fileOpPaste && len(res.moves) > 0 {
			// The batch moved some paths before it failed; land those so
			// the open tabs match the disk instead of the old paths.
			for _, mv := range res.moves {
				t.remapPaths(mv[0], mv[1])
			}
			t.clearTreeCaches()
			go t.loadStatus()
			a.revealTreePath(t, res.target)
		}
		if a.fileOpOpen && a.fileOpKind == res.kind && a.fileOpBase == res.base {
			a.fileOpErr, a.fileOpBusy = res.err.Error(), false
		} else {
			t.setErr("%s: %v", fileOpVerb(res.kind), res.err)
		}
		a.invalidate()
		return
	}
	if a.fileOpOpen && a.fileOpKind == res.kind && a.fileOpBase == res.base {
		a.fileOpOpen, a.fileOpBusy, a.fileOpErr = false, false, ""
	}
	switch res.kind {
	case fileOpRename, fileOpMove:
		t.remapPaths(res.oldPath, res.target)
		a.revealTreePath(t, res.target)
	case fileOpDelete:
		t.remapPaths(res.oldPath, "")
		if res.trashed {
			a.toast("info", "Moved to Trash: "+res.oldPath)
		} else {
			a.toast("info", "Deleted: "+res.oldPath)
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
			a.toast("info", fmt.Sprintf("Pasted %d item(s) into %s", len(res.moves), dirDisplay(res.target)))
		}
	}
	t.clearTreeCaches()
	go t.loadStatus()
	a.invalidate()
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
		ap := readerKeyPath(k)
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

// remapPaths moves every open face from old to new after a rename or
// move; new == "" is the delete shape and drops the faces instead.
// Dirty buffers were refused before the verb ran, so code tabs drop
// their editor and re-read from the new path; diff tabs under the old
// path close, because their side keys named the old status.
func (t *workspaceTab) remapPaths(old, new string) {
	if t == nil || old == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	drop := new == "" // a deleted path has no destination: its tabs close
	remap := func(p string) (string, bool) {
		if p == old {
			return new, true
		}
		if strings.HasPrefix(p, old+"/") {
			return new + p[len(old):], true
		}
		return p, false
	}
	if p, ok := remap(t.selPath); ok {
		if drop {
			t.selPath = ""
		} else {
			t.selPath = p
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
	if len(t.treeOpenDirs) > 0 {
		next := make(map[string]bool, len(t.treeOpenDirs))
		for dir, open := range t.treeOpenDirs {
			if remapped, ok := remap(dir); ok {
				if remapped != "" {
					next[remapped] = open
				}
				continue
			}
			next[dir] = open
		}
		t.treeOpenDirs = next
	}
	oldActive := t.activeFile
	kept := t.openFiles[:0]
	newActive, survived := -1, false
	for i := range t.openFiles {
		ft := t.openFiles[i]
		active := i == oldActive
		if ft.kind == fileDiff {
			if _, ok := remap(diffPathOf(ft.path)); ok {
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
		if _, ok := remap(readerKeyPath(t.readerListKey)); ok {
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

// ---- the dialog ----

// filesNewButton is the Files head's ghost create verb.
func (a *App) filesNewButton(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	base := t.newFileBase()
	btn := ui.ButtonBase(c.Key("files-new")).
		Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
		Radius(sz.RadiusS).Label("New file or folder")
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "plus-sign", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("New File…").Chosen() {
			a.askNewFile(t, base)
		}
		if m.Item("New Folder…").Chosen() {
			a.askNewFolder(t, base)
		}
	})
}

// newFileBase names the directory a create should start in: the
// selected directory, the selected file's directory, or the root.
func (t *workspaceTab) newFileBase() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	sel, ix := t.selPath, t.treeIndex
	t.mu.Unlock()
	if sel == "" {
		return ""
	}
	if ix != nil && ix.IsDir(sel) {
		return sel
	}
	return parentDir(sel)
}

// fileOpVerb names the operation for banners.
func fileOpVerb(kind fileOpKind) string {
	switch kind {
	case fileOpNewFile:
		return "create file"
	case fileOpNewFolder:
		return "create folder"
	case fileOpRename:
		return "rename"
	case fileOpMove:
		return "move"
	case fileOpDuplicate:
		return "duplicate"
	case fileOpDelete:
		return "delete"
	case fileOpPaste:
		return "paste"
	}
	return "file action"
}

func (a *App) fileOpTitle() string {
	switch a.fileOpKind {
	case fileOpNewFile:
		return "New file"
	case fileOpNewFolder:
		return "New folder"
	case fileOpRename:
		return "Rename"
	case fileOpMove:
		return "Move"
	}
	return "File"
}

func (a *App) fileOpPlaceholder() string {
	if a.fileOpKind == fileOpMove {
		return "Path relative to the repository…"
	}
	return "Name"
}

// fileOpHint names the directory the dialog works in.
func (a *App) fileOpHint() string {
	switch a.fileOpKind {
	case fileOpNewFile, fileOpNewFolder:
		return "Create in " + dirDisplay(a.fileOpBase)
	case fileOpRename:
		return "Rename in " + dirDisplay(parentDir(a.fileOpBase))
	case fileOpMove:
		return "Move " + a.fileOpBase
	}
	return ""
}

// commitLabel names the dialog's primary verb.
func (a *App) fileOpCommitLabel() string {
	switch a.fileOpKind {
	case fileOpNewFile, fileOpNewFolder:
		return "Create"
	case fileOpRename:
		return "Rename"
	case fileOpMove:
		return "Move"
	}
	return "OK"
}

// dirDisplay shows "" as the repository root.
func dirDisplay(p string) string {
	if p == "" {
		return "the repository root"
	}
	return p + "/"
}

// fileOpDialog draws the name/path dialog. Enter submits, Esc rides
// the backdrop, and a failure stays inline in the dialog.
func (a *App) fileOpDialog(c *ui.Context, tk theme, sz metrics) {
	if !a.fileOpOpen {
		return
	}
	ui.DialogBase(c, &a.fileOpOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		floatShell(c, tk, sz, a.fileOpTitle()).Width(floatPanelW).Gap(sz.Small).Children(func() {
			capsTitle(c, tk, sz, a.fileOpTitle())
			ui.Text(c, a.fileOpHint()).FontSize(sz.BodySize).TextColor(tk.Muted).
				Shrink(0).MaxLines(2)
			_, in := floatSearch(c, tk, sz, &a.fileOpText, a.fileOpPlaceholder())
			in.OnChange(func() {
				// A typed correction retires the previous refusal.
				if a.fileOpErr != "" {
					a.fileOpErr = ""
					a.invalidate()
				}
			})
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				if ev.Key == ui.KeyEnter {
					a.submitFileOp()
					return true
				}
				return false
			})
			if a.fileOpErr != "" {
				ui.Text(c, a.fileOpErr).FontSize(sz.BodySize).
					TextColor(tk.DeleText).MaxLines(3)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("file-op-cancel")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label("Cancel")
				cancel.Background(chrome.HoverFace(cancel, cancel.Hovered(), tk))
				cancel.Children(func() {
					ui.Text(c, "Cancel").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if cancel.Clicked() {
					a.fileOpOpen = false
				}
				commit := ui.ButtonBase(c.Key("file-op-commit")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).
					Label(a.fileOpCommitLabel())
				commit.Background(tk.Accent)
				commit.Children(func() {
					ui.Text(c, a.fileOpCommitLabel()).FontSize(sz.BodySize).
						TextColor(tk.OnAccent)
				})
				if commit.Clicked() {
					a.submitFileOp()
				}
			})
		})
	})
}

// submitFileOp validates the typed name/path and starts the verb.
func (a *App) submitFileOp() {
	if !a.fileOpOpen || a.fileOpBusy {
		return
	}
	t := a.tab()
	if t == nil {
		return
	}
	kind, base := a.fileOpKind, a.fileOpBase
	text := strings.TrimSpace(a.fileOpText)
	var oldPath, target string
	switch kind {
	case fileOpNewFile, fileOpNewFolder:
		if err := validName(text); err != nil {
			a.fileOpErr = err.Error()
			return
		}
		target = joinRel(base, text)
	case fileOpRename:
		if err := validName(text); err != nil {
			a.fileOpErr = err.Error()
			return
		}
		oldPath = base
		target = joinRel(parentDir(base), text)
		if target == oldPath {
			a.fileOpErr = "Enter a different name."
			return
		}
	case fileOpMove:
		oldPath = base
		rel, err := worktree.Rel(text)
		if err != nil {
			a.fileOpErr = err.Error()
			return
		}
		if rel == oldPath {
			a.fileOpErr = "The path is unchanged."
			return
		}
		target = rel
	default:
		return
	}
	a.fileOpErr, a.fileOpBusy = "", true
	a.startFileOp(t, kind, oldPath, target, false)
	a.invalidate()
}

// validName checks one typed name (no slashes, not a dot path).
func validName(name string) error {
	if name == "" {
		return errors.New("Enter a name.")
	}
	if strings.ContainsAny(name, `/\`) {
		return errors.New("A name may not contain a slash.")
	}
	if _, err := worktree.Rel(name); err != nil {
		return err
	}
	return nil
}

// joinRel joins a repository-relative directory and a name.
func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// parentDir names a path's parent directory ("" at the root).
func parentDir(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}
