package settings

// chrome.go defines what the app injects into the settings page: Chrome
// is the rendering, Host is one frame's values, verbs and editor state.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/antgroup/hugescm/internal/palette"
)

// Chrome is the app-side rendering the settings page rides on.
type Chrome struct {
	Theme    tokens.Theme
	Metrics  tokens.Metrics
	MonoFont string
	// Scrim is the modal backdrop's wash.
	Scrim ui.Color
}

// Profile is one named startup profile in the list.
type Profile struct {
	Name  string
	Shell string
}

// Stepper is one numeric pill's edit text.
type Stepper struct{ Text string }

// Values is one frame's snapshot of the stored preferences.
type Values struct {
	UIFont, CodeFont, Language string
	UISize, CodeSize, ZoomPct  int
	ProcessReadout             bool

	TermFontFamily  string
	TermFontPt      int
	TermLineHeight  float64
	TermLigatures   bool
	TermBoldColor   *string // bound directly to the custom-ink field
	TermCursor      string
	TermCursorBlink bool
	TermLightOpt    bool
	TermTheme       string
	TermThemeNames  []string
	TermShell       string
	TermCwd         string
	TermScrollback  int

	HasShells      bool
	Profiles       []Profile
	DefaultProfile string
}

// ProfileEditor is the profile modal's state and verbs. Open and the
// text fields are pointers into the app's state so a frame edits the
// stored draft in place.
type ProfileEditor struct {
	Open     *bool
	Idx      int // -1 stages a new profile
	Name     *string
	Shell    *string
	Cwd      *string
	ArgsText *string
	EnvText  *string
	Err      string
	Save     func()
	Cancel   func()
	Delete   func()        // delete the draft, then ask the app's confirm
	OpenAt   func(idx int) // the list's Edit / New profile
	AskDel   func(idx int) // the list's Delete
}

// KeyEditor is the one-line chord dialog's state and verbs.
type KeyEditor struct {
	Open   *bool
	Label  string
	Text   *string
	Err    string
	Save   func(restore bool)
	Cancel func()
}

// Verbs are the setters and other actions the panes call.
type Verbs struct {
	SetUIFont         func(string)
	SetCodeFont       func(string)
	SetLanguage       func(string)
	SetUISize         func(int)
	SetCodeSize       func(int)
	SetZoom           func(int)
	SetProcessReadout func(bool)

	SetFontFamily func(string)
	SetFontPt     func(int)
	SetLineHeight func(float64)
	SetLigatures  func(bool)
	SetBoldColor  func(string)
	SetCursor     func(string)
	SetBlink      func(bool)
	SetLightOpt   func(bool)
	SetTheme      func(string)

	SetShell          func(string)
	SetCwd            func(string)
	SetScrollback     func(int)
	SetDefaultProfile func(string)
	RestartShell      func()
	OpenLogs          func()
}

// Host is one frame's settings data, verbs and view state.
type Host struct {
	Values
	Verbs

	// Pane is the left nav's active section; SetPane lands a click.
	Pane    *int
	SetPane func(int)

	// The numeric pills' edit texts, owned by the app.
	UISizeText, CodeSizeText, PtText, LhText, ZoomText *Stepper

	// FontOptions and ShellOptions keep the platform's discovery in the
	// app; the page asks only while the pane that needs them is open.
	FontOptions  func(mono bool) []string
	ShellOptions func(current string) []string
	// PreviewTheme resolves a theme name to the palette a row previews.
	PreviewTheme func(name string) palette.Theme
	// BuildInfo and LogsDir are read only by the About pane.
	BuildInfo func() (version, commit, built string)
	LogsDir   func() string
	// KeyLabel prints an action's current chord.
	KeyLabel func(id string) string
	// OpenKeyEditor opens the chord dialog on one action.
	OpenKeyEditor func(id string)

	Profile ProfileEditor
	Key     KeyEditor
}
