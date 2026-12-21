package editor

// conflict.go presents the save baseline's refusal. The conflict state
// and its overwrite/reload actions stay in the app; the dialog copy and
// buttons are editor chrome.

import (
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

// ConflictAnswer is the save-conflict dialog's choice.
type ConflictAnswer uint8

const (
	ConflictCancel ConflictAnswer = iota
	ConflictReload
	ConflictOverwrite
)

// ConflictDialog asks what to do with a file another process moved after
// the tab read it; Escape asks nothing.
func ConflictDialog(open *ui.Signal[bool], path string, answer func(ConflictAnswer)) {
	if open == nil {
		return
	}
	msg := i18n.Sprintf("%v changed on disk after this tab read it. Overwrite it with your edits, reload the disk copy, or cancel.", path)
	ui.AlertDialog(open, i18n.T("File changed on disk"), msg,
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() { answer(ConflictCancel) }},
		// Reload also drops the buffer's edits: neither answer is the
		// focus default, so Enter cancels instead of losing work.
		ui.AlertButton{Label: i18n.T("Reload from disk"), Destructive: true, OnClick: func() { answer(ConflictReload) }},
		ui.AlertButton{Label: i18n.T("Overwrite"), Destructive: true, OnClick: func() { answer(ConflictOverwrite) }})
}
