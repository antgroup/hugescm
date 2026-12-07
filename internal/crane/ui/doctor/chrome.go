package doctor

// chrome.go defines the two things the app injects every frame: Chrome
// is the rendering (theme, size sheet, mono font, map colours) and Host
// is one frame's data, verbs and persistent view state.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// Chrome is the app-side rendering the doctor faces ride on.
type Chrome struct {
	Theme   tokens.Theme
	Metrics tokens.Metrics
	// MonoFont is the figures' and file rows' mono family.
	MonoFont string
	// MapTheme derives the bubble map's palette for an appearance.
	MapTheme func(dark bool) bubble.Theme
}

// Host is one frame's doctor data, verbs and per-tab view state. The
// app snapshots the report under its own lock before building a Host.
type Host struct {
	Report               git.DoctorReport
	Loaded, Busy, Failed bool
	Acting               bool // a diagnostic verb is in flight
	CanAbort             bool // the backend honors the abort verb
	Focus                string
	State                *State
	Banner               func(c *ui.Context) // nil when no error is showing
	Invalidate           func()
	OpenFile             func(path string)
	SetFocus             func(path string)
	AskAction            func(action git.DoctorAction)
	Rerun                func()
}
