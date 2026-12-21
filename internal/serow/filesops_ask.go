package serow

// filesops_ask.go opens the create, rename, move, duplicate and delete
// dialogs.

import (
	"path"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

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
	a.ensureFileOpsSignals()
	a.fileOpKind, a.fileOpBase = kind, base
	a.fileOpErr, a.fileOpBusy = "", false
	a.fileOpText.Set(text)
	a.fileOpOpen.Set(true)
	a.invalidate()
}

// askDuplicate copies path to a sibling " copy" name without a dialog.
func (a *App) askDuplicate(t *workspaceTab, p string) {
	if t == nil || a.blockDirty(t, p) {
		return
	}
	target := t.copyTarget(p)
	if target == "" {
		a.toast("error", i18n.Sprintf("Could not find a free copy name for %s", p))
		return
	}
	a.startFileOp(t, fileOpDuplicate, p, target, false)
}

// askDelete opens the destructive confirm for one row.
func (a *App) askDelete(t *workspaceTab, p string) {
	a.askDeleteMany(t, []string{p})
}

// askDeleteMany opens the destructive confirm for a batch. Every path
// must pass the dirty gate. The trash probe runs off the frame: a large
// selection would otherwise stat every path on the drawing thread, and
// the verb is chosen only when this platform can trash all of them.
func (a *App) askDeleteMany(t *workspaceTab, paths []string) {
	if t == nil || len(paths) == 0 {
		return
	}
	root := a.repoRoot()
	if root == "" {
		return
	}
	for _, p := range paths {
		if a.blockDirty(t, p) {
			return
		}
	}
	a.mu.Lock()
	a.deleteProbeGen++
	gen := a.deleteProbeGen
	a.deleteProbeRes = nil
	a.mu.Unlock()
	probe := append([]string(nil), paths...)
	go func() {
		trash := true
		for _, p := range probe {
			if !worktree.TrashAvailable(root, p) {
				trash = false
				break
			}
		}
		a.mu.Lock()
		if a.deleteProbeGen == gen {
			a.deleteProbeRes = &deleteProbe{gen: gen, root: root, paths: probe, trash: trash}
		}
		a.mu.Unlock()
		a.wake()
	}()
}
