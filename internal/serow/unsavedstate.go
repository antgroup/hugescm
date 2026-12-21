package serow

import "github.com/egoist/mygo/ui"

// unsavedstate.go holds the app-level unsaved gate's state: the dialog
// that stands before a window close or a repository switch.

// unsavedState is the app-level gate for window close and repository
// switches; a file tab's own close keeps the three-way dialog.
type unsavedState struct {
	unsavedConfirm *ui.Signal[bool]  // the dialog is up
	unsavedAction  unsavedActionKind // what waits behind it
	unsavedRepo    string            // the repository to open, for unsavedOpen
	unsavedBusy    bool              // the save-all write is in flight
	unsavedProceed bool              // the gate answered: let the action run
	unsavedResult  *unsavedResult    // the writer's landing, drained on the frame
	unsavedN       int               // the dirty buffer count the dialog names
	quitDone       bool              // test probe: the gate let the window close
}
