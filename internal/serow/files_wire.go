package serow

// files_wire.go is the Files view's wiring point for the dialog faces:
// it hands the app's dialog state and copy to internal/serow/ui/files.
// The tree rides internal/serow/views through views_wire.go.

import (
	"github.com/antgroup/hugescm/internal/serow/ui/files"
)

// filesDialogChrome builds the injected rendering for one dialog frame.
func (a *App) filesDialogChrome(tk theme, sz metrics) files.Chrome {
	return files.Chrome{Theme: tk, Metrics: sz, Scrim: scrimInk}
}

// filesNewButton is the Files head's ghost create verb.
func (a *App) filesNewButton(tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	files.NewButton(a.filesDialogChrome(tk, sz), files.NewButtonHost{
		NewFile:   func() { a.askNewFile(t, t.newFileBase()) },
		NewFolder: func() { a.askNewFolder(t, t.newFileBase()) },
	})
}

// fileOpDialog draws the name/path dialog over the app's operation
// state; the copy comes from the operation kind.
func (a *App) fileOpDialog(tk theme, sz metrics) {
	files.FileOpDialog(a.filesDialogChrome(tk, sz), files.FileOpHost{
		Open:        a.fileOpOpen,
		Text:        a.fileOpText,
		Err:         a.fileOpErr,
		Title:       a.fileOpTitle(),
		Hint:        a.fileOpHint(),
		Placeholder: a.fileOpPlaceholder(),
		Commit:      a.fileOpCommitLabel(),
		Submit:      a.submitFileOp,
		ClearError:  func() { a.fileOpErr = "" },
		Invalidate:  a.invalidate,
	})
}

// deleteConfirmDialog draws the Files delete confirm for one row or a
// batch; the trash probe's answer picks the verb.
func (a *App) deleteConfirmDialog() {
	if len(a.confirmDeletePaths) == 0 {
		return
	}
	files.DeleteConfirm(files.DeleteHost{
		Open:    a.confirmDelete,
		Count:   len(a.confirmDeletePaths),
		Subject: a.confirmDeletePaths[0],
		Trash:   a.deleteToTrash,
		Confirm: a.deleteConfirmed,
	})
}
