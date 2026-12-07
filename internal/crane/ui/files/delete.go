package files

// delete.go draws the Files delete confirm: the trash verb when the
// platform can trash the whole set, the permanent verb (with its
// warning) otherwise.

import (
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// DeleteConfirm draws the destructive confirm for one row or a batch.
func DeleteConfirm(c *ui.Context, h DeleteHost) {
	if h.Open == nil || !*h.Open || h.Count <= 0 {
		return
	}
	verb := "Move to Trash"
	msg := i18n.Sprintf("Move %v to the Trash?", h.Subject)
	title := "Delete"
	if h.Count > 1 {
		items := i18n.Sprintf("%d items", h.Count)
		verb = "Move to Trash"
		msg = i18n.Sprintf("Move %s to the Trash?", items)
		title = "Delete items"
	}
	if !h.Trash {
		verb = "Delete"
		if h.Count > 1 {
			msg = i18n.Sprintf("Delete %d items permanently? Untracked content cannot be recovered; tracked files can be restored from git.", h.Count)
		} else {
			msg = i18n.Sprintf("Delete %v permanently? Untracked content cannot be recovered; tracked files can be restored from git.", h.Subject)
		}
	}
	if ui.AlertDialogWith(c, h.Open, i18n.T(title), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T(verb), Destructive: true}) == 1 {
		h.Confirm()
	}
}
