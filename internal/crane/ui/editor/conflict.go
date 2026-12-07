package editor

// conflict.go presents the save baseline's refusal. The conflict state
// and its overwrite/reload actions stay in the app; the dialog copy and
// buttons are editor chrome.

import (
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// ConflictDialog asks what to do with a file another process moved after
// the tab read it. It returns the alert's answer: -1 still open, 0 cancel,
// 1 reload the disk copy, 2 overwrite it with the buffer.
func ConflictDialog(c *ui.Context, open *bool, path string) int {
	if !*open {
		*open = true
	}
	msg := i18n.Sprintf("%v changed on disk after this tab read it. Overwrite it with your edits, reload the disk copy, or cancel.", path)
	return ui.AlertDialogWith(c, open, i18n.T("File changed on disk"), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		// Reload also drops the buffer's edits: neither answer is the
		// focus default, so Enter cancels instead of losing work.
		ui.AlertButton{Label: i18n.T("Reload from disk"), Destructive: true},
		ui.AlertButton{Label: i18n.T("Overwrite"), Destructive: true})
}
