package files

// chrome.go defines the injected rendering and the dialog hosts.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// Chrome is the app-side rendering the dialog faces ride on.
type Chrome struct {
	Theme   tokens.Theme
	Metrics tokens.Metrics
	Scrim   ui.Color
}

// FileOpHost is one frame's file-op dialog state and verbs. The copy
// (title, hint, placeholder, commit label) is computed by the app from
// the operation kind.
type FileOpHost struct {
	Open        *bool
	Text        *string
	Err         string
	Title       string
	Hint        string
	Placeholder string
	Commit      string

	Submit     func()
	ClearError func()
	Invalidate func()
}

// NewButtonHost is the Files head's create menu: the verbs resolve the
// working directory in the app.
type NewButtonHost struct {
	NewFile   func()
	NewFolder func()
}

// DeleteHost is the delete confirm's copy and verb.
type DeleteHost struct {
	Open    *bool
	Count   int
	Subject string
	Trash   bool
	Confirm func()
}
