package diagnostics

// chrome.go defines the two things the app injects every frame: Chrome
// is the rendering (theme, size sheet, mono font, map colours) and Host
// is one frame's data, verbs and persistent view state.

import (
	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// Chrome is the app-side rendering the diagnostics faces ride on.
type Chrome struct {
	Theme   tokens.Theme
	Metrics tokens.Metrics
	// MonoFont is the figures' and file rows' mono family.
	MonoFont string
	// MapTheme derives the bubble map's palette for an appearance.
	MapTheme func(dark bool) bubble.Theme
}

// Host is one frame's diagnostics data, verbs and per-tab view state. The
// app snapshots the report under its own lock before building a Host.
type Host struct {
	Report               git.DiagnosticReport
	Loaded, Busy, Failed bool
	Acting               bool // a diagnostic verb is in flight
	CanAbort             bool // the backend honors the abort verb
	Focus                string
	State                *State
	Banner               func() // nil when no error is showing
	Invalidate           func()
	OpenFile             func(path string)
	SetFocus             func(path string)
	AskAction            func(action git.DiagnosticAction)
	Rerun                func()
	OpenWindow           func() // standalone diagnostics window; nil hides the verb
}
