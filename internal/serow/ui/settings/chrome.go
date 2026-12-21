package settings

// chrome.go defines what the app injects into the settings page: Chrome
// is the rendering, Host is one frame's values, verbs and editor state.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// Chrome is the app-side rendering the settings page rides on.
type Chrome struct {
	Theme    tokens.Theme
	Metrics  tokens.Metrics
	MonoFont string
	// Scrim is the modal backdrop's wash.
	Scrim s.Color
	// Glass says the window carries a material behind its surfaces.
	Glass bool
}

// Profile is one named startup profile in the list.
type Profile struct {
	Name  string
	Shell string
	Icon  string
	Color string
}

// Stepper is one numeric pill's edit text.
type Stepper struct{ Text *ui.Signal[string] }

// Values is one frame's snapshot of the stored preferences.
type Values struct {
	UIFont, CodeFont, Language string
	UISize, CodeSize, ZoomPct  int
	ProcessReadout             bool
	Minimap                    bool
	FollowSystem               bool
	Glass                      bool

	TermFontFamily         string
	TermFontPt             int
	TermLineHeight         float64
	TermLigatures          bool
	TermBoldColor          *ui.Signal[string] // bound directly to the custom-ink field
	TermCursor             string
	TermCursorBlink        bool
	TermLightOpt           bool
	TermTheme              string
	TermThemeNames         []string
	TermShell              string
	TermCWD                string
	TermSplitCWD           string
	TermScrollback         int
	TermRememberSessions   bool
	TermClipboardOSC52     string
	TermProgramResume      bool
	WindowCols, WindowRows int

	HasShells      bool
	Profiles       []Profile
	DefaultProfile string
}

// ProfileEditor is the profile modal's state and verbs. Open and the
// text fields are pointers into the app's state so a frame edits the
// stored draft in place.
type ProfileEditor struct {
	Open     *ui.Signal[bool]
	Idx      int // -1 stages a new profile
	Name     *ui.Signal[string]
	Shell    *ui.Signal[string]
	CWD      *ui.Signal[string]
	ArgsText *ui.Signal[string]
	EnvText  *ui.Signal[string]
	Icon     *ui.Signal[string]
	Color    *ui.Signal[string]
	Err      string
	Save     func()
	Cancel   func()
	Delete   func()        // delete the draft, then ask the app's confirm
	OpenAt   func(idx int) // the list's Edit / New profile
	AskDel   func(idx int) // the list's Delete
}

// CodeMapRow is one codepoint-map editor row's bound signals.
type CodeMapRow struct {
	Range, Family *ui.Signal[string]
}

// CodeMapEditor is the font fallback map modal's state and verbs.
type CodeMapEditor struct {
	Open   *ui.Signal[bool]
	Rows   []CodeMapRow
	Err    string
	Edit   func()
	Add    func()
	Del    func(int)
	Save   func()
	Cancel func()
}

// KeyEditor is the one-line chord dialog's state and verbs.
type KeyEditor struct {
	Open   *ui.Signal[bool]
	Label  string
	Text   *ui.Signal[string]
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
	SetMinimap        func(bool)

	SetFontFamily func(string)
	SetFontPt     func(int)
	SetLineHeight func(float64)
	SetLigatures  func(bool)
	SetBoldColor  func(string)
	SetCursor     func(string)
	SetBlink      func(bool)
	SetLightOpt   func(bool)
	SetTheme      func(string)

	SetFollowSystem    func(bool)
	SetGlass           func(bool)
	SetClipboardPolicy func(string)
	SetProgramResume   func(bool)
	SetWindowCols      func(int)
	SetWindowRows      func(int)

	SetShell            func(string)
	SetCWD              func(string)
	SetSplitCWD         func(string)
	SetScrollback       func(int)
	SetRememberSessions func(bool)
	SetDefaultProfile   func(string)
	RestartShell        func()
	OpenLogs            func()
}

// Host is one frame's settings data, verbs and view state.
type Host struct {
	Values
	Verbs

	// Pane is the left nav's active section; SetPane lands a click.
	Pane    *ui.Signal[int]
	SetPane func(int)

	// The numeric pills' edit texts, owned by the app.
	UISizeText, CodeSizeText, PtText, LhText, ZoomText *Stepper
	WindowColsText, WindowRowsText                     *Stepper

	// Scroll keeps the island's card stack where it was across the page's
	// rebuilds, so a control change does not jump back to its head.
	Scroll *ui.ScrollState
	// ProfilesScroll keeps the Startup pane's profile list where it was
	// across the same rebuilds.
	ProfilesScroll *ui.ScrollState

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
	CodeMap CodeMapEditor
	Key     KeyEditor
}
